import re
from datetime import datetime
from typing import Any

import pdfplumber

from statement_parsers.common.amounts import parse_amount
from statement_parsers.common.balance import BalanceCheckError
from statement_parsers.common.months import WIB, format_wib, parse_month
from statement_parsers.common.rows import cluster_words_into_lines, match_column
from statement_parsers.models import AccountInfo, PaymentHint, StatementOutput, Transaction

PERIOD_PATTERN = re.compile(
    r"Periode transaksi\s*:\s*(\d{1,2}\s+[A-Za-z]+\s+\d{4})\s*-\s*(\d{1,2}\s+[A-Za-z]+\s+\d{4})",
    re.IGNORECASE,
)
DATE_PATTERN = re.compile(r"^(\d{1,2})\s+([A-Za-z]+)\s+(\d{4})$")
ROW_DATE_PATTERN = re.compile(r"^(\d{2})/(\d{2})/(\d{4})$")
TIME_PATTERN = re.compile(r"^(\d{2}):(\d{2})$")
# "Total Coins didapatkan | Total Coins dipakai | Total pemasukan | Total pengeluaran" values.
TOTALS_PATTERN = re.compile(r"^(\d[\d.]*)\s+(\d[\d.]*)\s+Rp\s*(\d[\d.]*)\s+Rp\s*(\d[\d.]*)$", re.MULTILINE)
# Moving money between the GoPay balance and its Simpanan pocket. The row is printed once with
# a positive amount, yet the statement totals count it as both income and spending.
GOPAY_LATER = re.compile(r"^gopay later\b", re.IGNORECASE)
POCKET_TOPUP = re.compile(r"^(simpanan|tabungan) top up$", re.IGNORECASE)
PHONE_PATTERN = re.compile(r"\+?62\d{8,13}")

# A payment method is GoPay's own money: "Tabungan by Jago" is the GoPay balance (Saldo),
# "Simpanan" its savings pocket, plus GoPay Later and Coins. Anything else (plain "Jago" is
# Bank Jago) is another account paying through GoPay and is already in that account's statement.
GOPAY_OWN_METHOD = re.compile(r"^(gopay\b|tabungan by jago|simpanan)", re.IGNORECASE)


def _parse_period_date(text: str) -> datetime:
    m = DATE_PATTERN.match(text.strip())
    if not m:
        raise ValueError(f"Unreadable GoPay statement date: {text!r}")
    return datetime(int(m.group(3)), parse_month(m.group(2)), int(m.group(1)), tzinfo=WIB)


def _columns_from_header(line: list[dict[str, Any]]) -> dict[str, tuple[float, float]] | None:
    """Column ranges from the 'Tanggal Transaksi | ID transaksi | Metode pembayaran | Jumlah' header."""
    x: dict[str, float] = {}
    for i, w in enumerate(line):
        t = w["text"].lower()
        if t == "id" and i + 1 < len(line) and line[i + 1]["text"].lower() == "transaksi":
            x["id"] = float(w["x0"])
        elif t == "transaksi" and "tanggal" in x and "transaksi" not in x:
            x["transaksi"] = float(w["x0"])
        elif t in ("tanggal", "metode", "jumlah"):
            x[t] = float(w["x0"])
    if not {"tanggal", "transaksi", "id", "metode", "jumlah"} <= x.keys():
        return None
    return {
        "date": (x["tanggal"] - 5, x["transaksi"] - 3),
        "description": (x["transaksi"] - 3, x["id"] - 3),
        "id": (x["id"] - 3, x["metode"] - 3),
        "method": (x["metode"] - 3, x["jumlah"] - 25),
        "amount": (x["jumlah"] - 25, x["jumlah"] + 90),
    }


def _new_row(date: re.Match[str], page: int, line_idx: int) -> dict[str, Any]:
    return {
        "date": (int(date.group(3)), int(date.group(2)), int(date.group(1))),
        "time": None,
        "description": [],
        "id": [],
        "methods": [],
        "amount_text": "",
        "page": page,
        "row": line_idx,
    }


def parse_gopay(file_path: str, password: str | None = None) -> StatementOutput:
    """
    Parses a GoPay "Transaction History" e-statement.

    The statement lists every payment made through GoPay with the account that paid for it
    (the "Metode pembayaran" column) but prints no balances, only whole-statement totals.
    Purchases paid from a bank account such as Jago are already in that bank's statement, so
    only rows paid entirely with GoPay's own money (balance, Coins, Later) are imported; the
    rest are counted in `excluded_rows`. Coin rewards, whose amount is in coins rather than
    rupiah, are excluded the same way.

    Every row, imported or not, is checked against the printed totals, so a row that was
    missed or misread is rejected. The running balance is synthesised from zero.
    """
    period: tuple[datetime, datetime] | None = None
    totals: tuple[int, int, int, int] | None = None  # coins earned, coins used, income, expense
    phone: str | None = None

    rows: list[dict[str, Any]] = []
    row: dict[str, Any] | None = None

    with pdfplumber.open(file_path, password=password or "") as pdf:
        for page_idx, page in enumerate(pdf.pages, start=1):
            text = page.extract_text() or ""
            if period is None:
                pm = PERIOD_PATTERN.search(text)
                if pm:
                    period = (_parse_period_date(pm.group(1)), _parse_period_date(pm.group(2)))
            if totals is None:
                tm = TOTALS_PATTERN.search(text)
                if tm:
                    coins_in, coins_out = int(tm.group(1).replace(".", "")), int(tm.group(2).replace(".", ""))
                    totals = (coins_in, coins_out, parse_amount(tm.group(3)), parse_amount(tm.group(4)))
            if phone is None:
                ph = PHONE_PATTERN.search(text)
                if ph:
                    phone = ph.group(0)

            columns: dict[str, tuple[float, float]] | None = None
            for line_idx, line in enumerate(cluster_words_into_lines(page.extract_words()), start=1):
                header = _columns_from_header(line)
                if header:
                    columns = header
                    continue
                if columns is None:
                    continue

                cells: dict[str, list[str]] = {k: [] for k in columns}
                for w in line:
                    col = match_column(float(w["x0"]), float(w["x1"]), columns)
                    if col:
                        cells[col].append(w["text"])
                date_text = " ".join(cells["date"]).strip()

                dm = ROW_DATE_PATTERN.match(date_text)
                if dm:
                    row = _new_row(dm, page_idx, line_idx)
                    rows.append(row)
                    row["amount_text"] = "".join(cells["amount"]).strip()
                elif row is None:
                    continue
                elif TIME_PATTERN.match(date_text) and row["time"] is None:
                    row["time"] = date_text

                if cells["description"]:
                    row["description"].append(" ".join(cells["description"]))
                if cells["id"]:
                    row["id"].append("".join(cells["id"]))
                if cells["method"]:
                    row["methods"].append(" ".join(cells["method"]))

    if period is None:
        raise ValueError("GoPay statement period not found")
    if totals is None:
        raise ValueError("GoPay statement totals not found")
    if not rows:
        raise ValueError("No GoPay transactions found")

    coins_in, coins_out, stated_income, stated_expense = totals
    income = expense = 0
    parsed: list[dict[str, Any]] = []
    for r in rows:
        amount_text = r["amount_text"]
        if not amount_text:
            raise ValueError(f"GoPay row on page {r['page']} has no amount")
        in_rupiah = "rp" in amount_text.lower()
        amount = parse_amount(amount_text) if in_rupiah else None
        description = " ".join(" ".join(r["description"]).split())
        pocket = amount is not None and amount > 0 and bool(POCKET_TOPUP.match(description))
        if amount is not None:
            if amount > 0:
                income += amount
                if pocket:
                    expense += amount
            else:
                expense += -amount
        parsed.append({**r, "amount": amount, "pocket": pocket})

    # Spending is printed net of the coins applied to it, so it may be up to the coins used
    # below the rows' sum; income has no such adjustment.
    coins_used_minor = coins_out * 100
    if income != stated_income:
        raise BalanceCheckError(
            page=1, row=0, prev_balance=0, amount=income,
            actual_balance=stated_income, expected_balance=income,
        )
    if not (stated_expense <= expense <= stated_expense + coins_used_minor):
        raise BalanceCheckError(
            page=1, row=0, prev_balance=0, amount=-expense,
            actual_balance=-stated_expense, expected_balance=-expense,
        )

    transactions: list[Transaction] = []
    hints: list[PaymentHint] = []
    balance = 0
    for r in parsed:
        funded_by_gopay = bool(r["methods"]) and all(GOPAY_OWN_METHOD.match(m.strip()) for m in r["methods"])
        year, month, day = r["date"]
        hour, minute = (int(p) for p in (r["time"] or "00:00").split(":"))
        posted_at = datetime(year, month, day, hour, minute, tzinfo=WIB)
        description = " ".join(" ".join(r["description"]).split())
        if r["amount"] is not None and r["amount"] < 0 and not funded_by_gopay:
            hints.append(PaymentHint(
                posted_at=format_wib(posted_at), amount=r["amount"], merchant=description,
                ref="".join(r["id"]) or None,
            ))
        if r["amount"] is None or not funded_by_gopay or r["pocket"]:
            continue

        if any(GOPAY_LATER.match(m.strip()) for m in r["methods"]):
            description += " (GoPay Later)"  # lets a rule tell credit purchases from balance ones
        balance += r["amount"]
        transactions.append(Transaction(
            posted_at=format_wib(posted_at),
            amount=r["amount"],
            balance=balance,
            description=description,
            ref="".join(r["id"]) or None,
            type="income" if r["amount"] > 0 else "expense",
        ))

    excluded = len(parsed) - len(transactions)
    if not transactions and not hints:
        raise ValueError(
            f"Nothing to import: all {len(parsed)} rows in this GoPay statement were paid from "
            "another account (such as Jago) or are Coin rewards. Those payments are already in "
            "the other account's own statement, and none used GoPay balance this month"
        )

    account_no = None
    if phone:
        digits = re.sub(r"\D", "", phone)
        account_no = "0" + digits[2:] if digits.startswith("62") else digits

    period_start, period_end = period
    return StatementOutput(
        account=AccountInfo(provider="gopay", account_no=account_no, account_name="GoPay"),
        period_start=format_wib(period_start),
        period_end=format_wib(period_end.replace(hour=23, minute=59, second=59)),
        opening_balance=0,
        closing_balance=balance,
        transactions=transactions,
        excluded_rows=excluded,
        payment_hints=hints,
    )
