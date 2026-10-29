import html
import re
from datetime import datetime
from typing import Any
import pdfplumber

from statement_parsers.common.amounts import parse_amount
from statement_parsers.common.balance import check_running_balance
from statement_parsers.common.months import parse_month, WIB, format_wib
from statement_parsers.common.rows import cluster_words_into_lines, match_column
from statement_parsers.models import AccountInfo, StatementOutput, Transaction

# Jago column horizontal ranges (x0 to x1 in points)
# Based on standard Bank Jago e-statement A4 layout (width ~595pt)
JAGO_COLUMNS = {
    "date_time": (25.0, 115.0),
    "source_target": (115.0, 220.0),
    "description": (220.0, 360.0),
    "notes": (360.0, 430.0),
    "amount": (430.0, 510.0),
    "balance": (510.0, 585.0),
}

# Real Jago exports are rendered on a much wider page (~1850pt) with different
# proportions than the sample layout above. Column bounds are fractions of the
# page width, measured from the header row (Tanggal, Sumber/Tujuan, Rincian,
# Catatan, Jumlah, Saldo).
JAGO_WIDE_PAGE_MIN_WIDTH = 1000.0
JAGO_WIDE_COLUMN_FRACTIONS = {
    "date_time": (0.0, 0.135),
    "source_target": (0.135, 0.31),
    "description": (0.31, 0.475),
    "notes": (0.475, 0.70),
    "amount": (0.70, 0.84),
    "balance": (0.84, 1.0),
}


def columns_for_page(page_width: float) -> dict[str, tuple[float, float]]:
    if page_width < JAGO_WIDE_PAGE_MIN_WIDTH:
        return JAGO_COLUMNS
    return {
        name: (lo * page_width, hi * page_width)
        for name, (lo, hi) in JAGO_WIDE_COLUMN_FRACTIONS.items()
    }


DATE_PATTERN = re.compile(r"^(\d{1,2})\s+([A-Za-z]{3,})\s+(\d{4})")
TIME_PATTERN = re.compile(r"^(\d{1,2})[.:](\d{2})")


def parse_jago(pdf_path: str) -> StatementOutput:
    """
    Parses Bank Jago statement PDF.
    Extracts transactions, validates running balances, and returns StatementOutput.
    """
    transactions: list[Transaction] = []
    raw_rows_for_balance: list[dict[str, Any]] = []

    account_no: str | None = None
    account_name: str | None = "Kantong Utama"
    period_start: str | None = None
    period_end: str | None = None
    opening_balance: int = 0
    opening_balance_found: bool = False
    closing_balance: int = 0
    closing_balance_found: bool = False

    with pdfplumber.open(pdf_path) as pdf:
        total_pages = len(pdf.pages)

        # Inspect first page for account metadata
        first_page_text = pdf.pages[0].extract_text() or ""
        acct_match = re.search(r"(?:No\.?\s*Kantong|Account\s*No\.?|Nomor\s*Rekening)\s*[:]\s*([0-9\-]+)", first_page_text, re.IGNORECASE)
        if acct_match:
            account_no = acct_match.group(1).replace("-", "").strip()

        name_match = re.search(r"Nama\s*Kantong\s*[:]\s*([^\n\r]+)", first_page_text, re.IGNORECASE)
        if name_match:
            account_name = name_match.group(1).strip()

        bal_match = re.search(r"Saldo\s*Awal\s*[:]?\s*([0-9.,+\-]+)", first_page_text, re.IGNORECASE)
        if bal_match:
            opening_balance = parse_amount(bal_match.group(1))
            opening_balance_found = True

        bal_end_match = re.search(r"Saldo\s*Akhir\s*[:]?\s*([0-9.,+\-]+)", first_page_text, re.IGNORECASE)
        if bal_end_match:
            closing_balance = parse_amount(bal_end_match.group(1))
            closing_balance_found = True

        row_counter = 0

        for page_idx, page in enumerate(pdf.pages, start=1):
            words = page.extract_words()
            if not words:
                continue

            lines = cluster_words_into_lines(words, y_tolerance=3.5)
            columns = columns_for_page(float(page.width))

            current_txn: dict[str, Any] | None = None

            def flush_txn():
                nonlocal current_txn, row_counter
                if not current_txn:
                    return

                # Must have amount and balance
                if current_txn.get("amount") is not None and current_txn.get("balance") is not None:
                    row_counter += 1
                    desc = html.unescape(" ".join(current_txn["description_words"])).strip()
                    src_tgt = html.unescape(" ".join(current_txn["source_target_words"])).strip()
                    notes = html.unescape(" ".join(current_txn["notes_words"])).strip()

                    full_desc = desc
                    if notes:
                        full_desc = f"{desc} ({notes})" if desc else notes

                    counterparty_name = None
                    counterparty_bank = None
                    counterparty_account = None

                    # Parse counterparty if present in source_target
                    if src_tgt:
                        bank_match = re.search(r"(BCA Digital|SeaBank|BCA|Mandiri|BRI|BNI|GoPay|OVO|DANA)\s*(\d+)?", src_tgt, re.IGNORECASE)
                        if bank_match:
                            counterparty_bank = bank_match.group(1)
                            if bank_match.group(2):
                                counterparty_account = bank_match.group(2)
                        else:
                            counterparty_name = src_tgt

                    amt = current_txn["amount"]
                    bal = current_txn["balance"]
                    dt_iso = current_txn["posted_at"]

                    t = Transaction(
                        posted_at=dt_iso,
                        amount=amt,
                        balance=bal,
                        description=full_desc if full_desc else src_tgt,
                        counterparty_name=counterparty_name,
                        counterparty_bank=counterparty_bank,
                        counterparty_account=counterparty_account,
                        ref=current_txn.get("ref"),
                        type="expense" if amt < 0 else "income",
                    )
                    transactions.append(t)
                    raw_rows_for_balance.append({
                        "amount": amt,
                        "balance": bal,
                        "page": current_txn["page"],
                        "row": row_counter,
                    })

                current_txn = None

            for line in lines:
                line_text = " ".join(w["text"] for w in line)

                # Skip header/footer lines
                if any(hdr in line_text.lower() for hdr in ["saldo awal", "saldo akhir", "tanggal & waktu", "rincian transaksi", "sumber/tujuan", "kantong utama", "halaman", "page"]):
                    # Check for opening/closing balance metadata if present
                    if not opening_balance_found:
                        bal_match = re.search(r"Saldo\s*Awal\s*[:]?\s*([0-9.,+\-]+)", line_text, re.IGNORECASE)
                        if bal_match:
                            opening_balance = parse_amount(bal_match.group(1))
                            opening_balance_found = True
                    if not closing_balance_found:
                        bal_end_match = re.search(r"Saldo\s*Akhir\s*[:]?\s*([0-9.,+\-]+)", line_text, re.IGNORECASE)
                        if bal_end_match:
                            closing_balance = parse_amount(bal_end_match.group(1))
                            closing_balance_found = True
                    continue

                # Check if this line starts a new transaction
                first_word = line[0]
                first_col = match_column(float(first_word["x0"]), float(first_word["x1"]), columns)

                # Check date pattern
                date_match = DATE_PATTERN.match(line_text)
                if first_col == "date_time" and date_match:
                    flush_txn()

                    day = int(date_match.group(1))
                    month = parse_month(date_match.group(2))
                    year = int(date_match.group(3))
                    dt = datetime(year, month, day, 0, 0, 0, tzinfo=WIB)

                    current_txn = {
                        "posted_at": format_wib(dt),
                        "description_words": [],
                        "source_target_words": [],
                        "notes_words": [],
                        "amount": None,
                        "balance": None,
                        "page": page_idx,
                        "ref": None,
                    }

                if current_txn is not None:
                    # Distribute words of this line to their respective columns
                    for w in line:
                        col = match_column(float(w["x0"]), float(w["x1"]), columns)
                        text = w["text"]

                        if col == "date_time":
                            time_match = TIME_PATTERN.match(text)
                            if time_match and current_txn:
                                h, m = int(time_match.group(1)), int(time_match.group(2))
                                base_dt = datetime.fromisoformat(current_txn["posted_at"])
                                new_dt = base_dt.replace(hour=h, minute=m)
                                current_txn["posted_at"] = format_wib(new_dt)
                        elif col == "source_target":
                            current_txn["source_target_words"].append(text)
                        elif col == "description":
                            # Check for ref like #F-1234
                            ref_match = re.search(r"(#[A-Za-z0-9\-]+)", text)
                            if ref_match:
                                current_txn["ref"] = ref_match.group(1)
                            current_txn["description_words"].append(text)
                        elif col == "notes":
                            current_txn["notes_words"].append(text)
                        elif col == "amount":
                            try:
                                current_txn["amount"] = parse_amount(text)
                            except Exception:
                                pass
                        elif col == "balance":
                            try:
                                current_txn["balance"] = parse_amount(text)
                            except Exception:
                                pass

            flush_txn()

    # Enforce mandatory running balance check
    check_running_balance(
        raw_rows_for_balance,
        initial_balance=opening_balance if opening_balance_found else None,
    )

    if transactions:
        period_start = transactions[0].posted_at
        period_end = transactions[-1].posted_at
        if not opening_balance_found:
            opening_balance = transactions[0].balance - transactions[0].amount
        if not closing_balance_found:
            closing_balance = transactions[-1].balance
    else:
        period_start = format_wib(datetime.now(WIB))
        period_end = period_start

    return StatementOutput(
        account=AccountInfo(
            provider="jago",
            account_no=account_no,
            account_name=account_name,
        ),
        period_start=period_start,
        period_end=period_end,
        opening_balance=opening_balance,
        closing_balance=closing_balance,
        transactions=transactions,
    )
