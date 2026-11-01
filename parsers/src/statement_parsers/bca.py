import calendar
import re
from datetime import datetime
from typing import Any

import pdfplumber

from statement_parsers.common.balance import BalanceCheckError
from statement_parsers.common.months import parse_month, WIB, format_wib
from statement_parsers.common.rows import cluster_words_into_lines, match_column
from statement_parsers.models import AccountInfo, StatementOutput, Transaction

# Column ranges on the "TANGGAL | KETERANGAN | CBG | MUTASI | SALDO" table; refined per page
# from the header row. KETERANGAN holds two columns: the transaction kind ("BI-FAST CR") and
# its details, one item per line.
DEFAULT_COLUMNS = {
    "date": (28.0, 83.0),
    "kind": (83.0, 189.0),
    "detail": (189.0, 303.0),
    "branch": (303.0, 350.0),
    "amount": (350.0, 476.0),
    "balance": (476.0, 620.0),
}

DATE_PATTERN = re.compile(r"^(\d{2})/(\d{2})$")
ACCOUNT_NO_PATTERN = re.compile(r"NO\.\s*REKENING\s*:\s*(\d+)", re.IGNORECASE)
PERIOD_PATTERN = re.compile(r"PERIODE\s*:\s*([A-Za-z]+)\s+(\d{4})", re.IGNORECASE)
# Summary under the last table: "SALDO AWAL : 0.00", "MUTASI CR : 9,700,000.00 2", ...
SUMMARY_PATTERN = re.compile(r"^(SALDO AWAL|MUTASI CR|MUTASI DB|SALDO AKHIR)\s*:\s*([\d,]+\.\d{2})(?:\s+(\d+))?$")
AMOUNT_PATTERN = re.compile(r"^[\d,]+\.\d{2}$")
# A row's detail lines sit ~12pt apart; text further below the last one is past the table
# (the "continued" note or the summary), not another detail.
MAX_DETAIL_GAP = 20.0

# BI-FAST rows name the other bank by its clearing code.
BANK_CODES = {
    "002": "BRI",
    "008": "Mandiri",
    "009": "BNI",
    "011": "Danamon",
    "013": "Permata",
    "014": "BCA",
    "022": "CIMB Niaga",
    "451": "BSI",
    "501": "BCA Digital",
    "535": "SeaBank",
    "542": "Jago",
}


def _parse_bca_amount(text: str) -> int:
    """'9,000,000.00' -> 900000000. BCA uses ',' for thousands and '.' for decimals."""
    whole, cents = text.replace(",", "").split(".")
    return int(whole) * 100 + int(cents)


def _columns_from_header(line: list[dict[str, Any]]) -> dict[str, tuple[float, float]] | None:
    """Derives column ranges from the 'TANGGAL KETERANGAN CBG MUTASI SALDO' header."""
    x = {w["text"].upper(): float(w["x0"]) for w in line}
    if not {"TANGGAL", "KETERANGAN", "CBG", "MUTASI", "SALDO"} <= x.keys():
        return None
    return {
        "date": (x["TANGGAL"] - 5, x["TANGGAL"] + 50),
        "kind": (x["TANGGAL"] + 50, x["KETERANGAN"] + 25),
        "detail": (x["KETERANGAN"] + 25, x["CBG"] - 5),
        "branch": (x["CBG"] - 5, x["MUTASI"] - 30),
        "amount": (x["MUTASI"] - 30, x["SALDO"] - 25),
        "balance": (x["SALDO"] - 25, x["SALDO"] + 120),
    }


def _counterparty(kind: str, details: list[str]) -> tuple[str | None, str | None, str | None]:
    """(name, bank, account) from a row's detail lines, for the layouts that carry them."""
    # BI-FAST: "BIF TRANSFER DR" / "<bank code>" / "<name>"
    if kind.startswith("BI-FAST") and len(details) >= 3 and re.fullmatch(r"\d{3}", details[1]):
        return details[2], BANK_CODES.get(details[1]), None
    # Virtual-account payment: "<ref>/FTFVA/<id>" / "<code>/<payee>" / ... / "<VA number>"
    if details and "/FTFVA/" in details[0] and len(details) >= 2:
        name = details[1].split("/", 1)[-1].strip() or None
        account = details[-1] if re.fullmatch(r"\d{6,}", details[-1]) else None
        return name, None, account
    return None, None, None


def _description(kind: str, details: list[str]) -> str:
    """'BI-FAST CR | BIF TRANSFER DR | BCA Digital | JANE DOE': the bank code read as a name."""
    parts = [kind]
    for i, d in enumerate(details):
        if d == "-":
            continue
        if i == 1 and kind.startswith("BI-FAST") and d in BANK_CODES:
            d = BANK_CODES[d]
        parts.append(d)
    return " | ".join(p for p in parts if p)


def parse_bca(pdf_path: str, password: str | None = None) -> StatementOutput:
    """
    Parses a BCA "Laporan Mutasi Rekening" e-statement (one calendar month). Rows give the
    day and month only; debits carry a "DB" mark after the amount. The balance is printed
    on some rows only, so the running balance is checked wherever it is printed, and the
    summary under the table (opening, credit and debit totals with row counts, closing)
    must match the rows exactly.
    """
    account_no: str | None = None
    period_month: int | None = None
    period_year: int | None = None
    opening: int | None = None
    summary: dict[str, tuple[int, int | None]] = {}

    rows: list[dict[str, Any]] = []
    columns = dict(DEFAULT_COLUMNS)

    with pdfplumber.open(pdf_path, password=password or "") as pdf:
        for page_idx, page in enumerate(pdf.pages, start=1):
            lines = cluster_words_into_lines(page.extract_words())
            # The address and notes above the table are not rows; each page repeats them.
            table_started = False
            last_top = 0.0
            for line_idx, line in enumerate(lines, start=1):
                text = " ".join(w["text"] for w in line).strip()

                if account_no is None:
                    am = ACCOUNT_NO_PATTERN.search(text)
                    if am:
                        account_no = am.group(1)
                if period_year is None:
                    pm = PERIOD_PATTERN.search(text)
                    if pm:
                        period_month, period_year = parse_month(pm.group(1)), int(pm.group(2))

                sm = SUMMARY_PATTERN.match(text)
                if sm:
                    count = int(sm.group(3)) if sm.group(3) else None
                    summary[sm.group(1)] = (_parse_bca_amount(sm.group(2)), count)
                    table_started = False
                    continue

                header_cols = _columns_from_header(line)
                if header_cols:
                    columns = header_cols
                    table_started = True
                    continue
                if not table_started:
                    continue
                top = float(line[0]["top"])
                if text.upper().startswith("BERSAMBUNG"):
                    table_started = False
                    continue

                cells: dict[str, list[str]] = {k: [] for k in columns}
                for w in line:
                    col = match_column(float(w["x0"]), float(w["x1"]), columns)
                    if col:
                        cells[col].append(w["text"])
                date_text = " ".join(cells["date"])
                kind = " ".join(cells["kind"]).strip()
                detail = " ".join(cells["detail"]).strip()
                amount_cells = cells["amount"]
                balance_text = " ".join(cells["balance"]).strip()

                dm = DATE_PATTERN.match(date_text)
                # Rows booked after the cut-off print "PEND" instead of a date.
                is_pending = date_text.upper() == "PEND"
                if not dm and not is_pending:
                    # Continuation line: the next detail of the row above. A "TANGGAL :29/10"
                    # in the kind column is the transaction's own date, not a detail.
                    if rows and rows[-1]["page"] == page_idx and detail and top - last_top <= MAX_DETAIL_GAP:
                        rows[-1]["details"].append(detail)
                        last_top = top
                    continue

                last_top = top
                if kind.upper() == "SALDO AWAL":
                    if AMOUNT_PATTERN.match(balance_text):
                        opening = _parse_bca_amount(balance_text)
                    continue

                amount_texts = [t for t in amount_cells if AMOUNT_PATTERN.match(t)]
                if not amount_texts:
                    continue
                amount = _parse_bca_amount(amount_texts[0])
                if any(t.upper() == "DB" for t in amount_cells):
                    amount = -amount

                rows.append({
                    "day": int(dm.group(1)) if dm else None,
                    "month": int(dm.group(2)) if dm else None,
                    "kind": kind,
                    "details": [detail] if detail else [],
                    "amount": amount,
                    "balance": _parse_bca_amount(balance_text) if AMOUNT_PATTERN.match(balance_text) else None,
                    "page": page_idx,
                    "row": line_idx,
                })

    if period_month is None or period_year is None:
        raise ValueError("BCA statement period not found")
    if "SALDO AWAL" not in summary or "SALDO AKHIR" not in summary:
        raise ValueError("BCA statement summary (SALDO AWAL / SALDO AKHIR) not found")
    if opening is None:
        opening = summary["SALDO AWAL"][0]

    period_start = datetime(period_year, period_month, 1, tzinfo=WIB)
    last_day = calendar.monthrange(period_year, period_month)[1]
    period_end = datetime(period_year, period_month, last_day, 23, 59, 59, tzinfo=WIB)

    balance = opening
    out: list[Transaction] = []
    for r in rows:
        prev = balance
        balance += r["amount"]
        if r["balance"] is not None and r["balance"] != balance:
            raise BalanceCheckError(
                page=r["page"],
                row=r["row"],
                prev_balance=prev,
                amount=r["amount"],
                actual_balance=r["balance"],
                expected_balance=balance,
            )

        if r["day"] is None:
            posted = period_end.replace(hour=0, minute=0, second=0)
        else:
            # A January row on a December statement belongs to the next year.
            year = period_year + 1 if r["month"] < period_month else period_year
            posted = datetime(year, r["month"], r["day"], tzinfo=WIB)

        name, bank, account = _counterparty(r["kind"], r["details"])
        ref = r["details"][0] if r["details"] and "/" in r["details"][0] and " " not in r["details"][0] else None
        out.append(Transaction(
            posted_at=format_wib(posted),
            amount=r["amount"],
            balance=balance,
            description=_description(r["kind"], r["details"]),
            counterparty_name=name,
            counterparty_bank=bank,
            counterparty_account=account,
            ref=ref,
            type="income" if r["amount"] > 0 else "expense",
        ))

    # The summary is the only check on rows whose balance is not printed: a missing or
    # altered row changes a total or a count.
    def _check_summary(key: str, actual: int, actual_count: int | None = None) -> None:
        if key not in summary:
            return
        printed, count = summary[key]
        if printed != actual or (count is not None and actual_count is not None and count != actual_count):
            last = rows[-1] if rows else {"page": 1, "row": 1}
            raise BalanceCheckError(
                page=last["page"],
                row=last["row"],
                prev_balance=opening,
                amount=actual - opening if key == "SALDO AKHIR" else actual,
                actual_balance=printed,
                expected_balance=actual,
            )

    credits = [r["amount"] for r in rows if r["amount"] > 0]
    debits = [-r["amount"] for r in rows if r["amount"] < 0]
    _check_summary("SALDO AWAL", opening)
    _check_summary("MUTASI CR", sum(credits), len(credits))
    _check_summary("MUTASI DB", sum(debits), len(debits))
    _check_summary("SALDO AKHIR", balance)

    return StatementOutput(
        account=AccountInfo(provider="bca", account_no=account_no, account_name="BCA"),
        period_start=format_wib(period_start),
        period_end=format_wib(period_end),
        opening_balance=opening,
        closing_balance=balance,
        transactions=out,
    )
