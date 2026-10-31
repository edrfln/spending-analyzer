import re
from datetime import datetime
from typing import Any
import pdfplumber

from statement_parsers.common.amounts import parse_amount
from statement_parsers.common.balance import check_running_balance
from statement_parsers.common.months import parse_month, WIB, format_wib
from statement_parsers.common.rows import cluster_words_into_lines, match_column
from statement_parsers.models import AccountInfo, StatementOutput, Transaction

SEABANK_COLUMNS = {
    "date": (20.0, 90.0),
    "description": (90.0, 290.0),
    "keluar": (290.0, 390.0),
    "masuk": (390.0, 490.0),
    "saldo": (490.0, 585.0),
}

# Text that ends the transaction table on a page; everything after it is not a transaction.
END_OF_TABLE_MARKERS = ("deposito - rincian", "total bunga", "ketentuan umum")

DATE_SEABANK_PATTERN = re.compile(r"^(\d{1,2})\s+([A-Za-z]{3})")
PERIOD_PATTERN = re.compile(r"(\d{1,2}\s+[A-Za-z]{3,}\s+\d{4})\s*(?:sampai|-|to)\s*(\d{1,2}\s+[A-Za-z]{3,}\s+\d{4})", re.IGNORECASE)


def parse_seabank(pdf_path: str) -> StatementOutput:
    """
    Parses SeaBank "Rekening Koran" statement PDF.
    Extracts transactions, validates running balances, and returns StatementOutput.
    """
    account_no: str | None = None
    account_name: str | None = "Rekening Koran"
    period_start_dt: datetime | None = None
    period_end_dt: datetime | None = None
    statement_year: int = datetime.now().year

    opening_balance: int = 0
    opening_balance_found: bool = False
    closing_balance: int = 0
    closing_balance_found: bool = False
    total_keluar: int = 0
    total_masuk: int = 0

    transactions: list[Transaction] = []
    raw_rows_for_balance: list[dict[str, Any]] = []

    with pdfplumber.open(pdf_path) as pdf:
        first_page_text = pdf.pages[0].extract_text() or ""

        # Extract account number
        acct_match = re.search(r"(?:No\.?\s*Rekening|Account\s*No\.?)\s*[:]?\s*([0-9\-]+)", first_page_text, re.IGNORECASE)
        if acct_match:
            account_no = acct_match.group(1).replace("-", "").strip()

        name_match = re.search(r"(?:Nama\s*Pemilik|Account\s*Name)\s*[:]?\s*([^\n\r]+?)(?:\s+Saldo|\s*$|\n)", first_page_text, re.IGNORECASE)
        if name_match:
            account_name = name_match.group(1).strip()

        # Extract period
        period_match = PERIOD_PATTERN.search(first_page_text)
        if period_match:
            start_str, end_str = period_match.group(1), period_match.group(2)
            sp = start_str.split()
            ep = end_str.split()
            statement_year = int(sp[2])
            period_start_dt = datetime(int(sp[2]), parse_month(sp[1]), int(sp[0]), 0, 0, 0, tzinfo=WIB)
            period_end_dt = datetime(int(ep[2]), parse_month(ep[1]), int(ep[0]), 23, 59, 59, tzinfo=WIB)

        # Extract summary balances if present
        saldo_awal_match = re.search(r"Saldo\s*Awal\s*[:]?\s*([0-9.,+\-]+)", first_page_text, re.IGNORECASE)
        if saldo_awal_match:
            opening_balance = parse_amount(saldo_awal_match.group(1))
            opening_balance_found = True

        saldo_akhir_match = re.search(r"Saldo\s*Akhir\s*[:]?\s*([0-9.,+\-]+)", first_page_text, re.IGNORECASE)
        if saldo_akhir_match:
            closing_balance = parse_amount(saldo_akhir_match.group(1))
            closing_balance_found = True

        keluar_match = re.search(r"(?:Transaksi\s*Keluar|Total\s*Keluar)\s*[:]?\s*([0-9.,+\-]+)", first_page_text, re.IGNORECASE)
        if keluar_match:
            total_keluar = parse_amount(keluar_match.group(1))

        masuk_match = re.search(r"(?:Transaksi\s*Masuk|Total\s*Masuk)\s*[:]?\s*([0-9.,+\-]+)", first_page_text, re.IGNORECASE)
        if masuk_match:
            total_masuk = parse_amount(masuk_match.group(1))

        row_counter = 0

        for page_idx, page in enumerate(pdf.pages, start=1):
            words = page.extract_words()
            if not words:
                continue

            lines = cluster_words_into_lines(words, y_tolerance=3.5)
            current_txn: dict[str, Any] | None = None
            # Set once the transaction table is over: the deposit-interest summary and the
            # terms that follow it carry numbers ("TOTAL BUNGA: 0") that are not transactions.
            table_ended = False

            def flush_txn():
                nonlocal current_txn, row_counter
                if not current_txn:
                    return

                if current_txn.get("amount") is not None and current_txn.get("balance") is not None:
                    row_counter += 1
                    desc = " ".join(current_txn["description_words"]).strip()
                    amt = current_txn["amount"]
                    bal = current_txn["balance"]

                    counterparty_name = None
                    counterparty_bank = None
                    counterparty_account = None

                    # Check for bank/account in description
                    bank_match = re.search(r"(BCA Digital|SeaBank|Jago|BCA|Mandiri|BRI|BNI|GoPay|ShopeePay|SpayLater|Indodana)\s*(\d+)?", desc, re.IGNORECASE)
                    if bank_match:
                        counterparty_bank = bank_match.group(1)
                        if bank_match.group(2):
                            counterparty_account = bank_match.group(2)

                    t = Transaction(
                        posted_at=current_txn["posted_at"],
                        amount=amt,
                        balance=bal,
                        description=desc,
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

                if any(marker in line_text.lower() for marker in END_OF_TABLE_MARKERS):
                    flush_txn()
                    table_ended = True
                if table_ended:
                    continue

                if any(hdr in line_text.lower() for hdr in ["saldo awal", "saldo akhir", "transaksi masuk", "transaksi keluar", "rekening koran", "halaman", "page"]):
                    if not opening_balance_found:
                        sa_m = re.search(r"Saldo\s*Awal\s*[:]?\s*([0-9.,+\-]+)", line_text, re.IGNORECASE)
                        if sa_m:
                            opening_balance = parse_amount(sa_m.group(1))
                            opening_balance_found = True
                    if not closing_balance_found:
                        se_m = re.search(r"Saldo\s*Akhir\s*[:]?\s*([0-9.,+\-]+)", line_text, re.IGNORECASE)
                        if se_m:
                            closing_balance = parse_amount(se_m.group(1))
                            closing_balance_found = True
                    continue

                first_word = line[0]
                first_col = match_column(float(first_word["x0"]), float(first_word["x1"]), SEABANK_COLUMNS)
                date_match = DATE_SEABANK_PATTERN.match(line_text)

                if first_col == "date" and date_match:
                    flush_txn()

                    day = int(date_match.group(1))
                    month = parse_month(date_match.group(2))
                    dt = datetime(statement_year, month, day, 0, 0, 0, tzinfo=WIB)

                    current_txn = {
                        "posted_at": format_wib(dt),
                        "description_words": [],
                        "amount": None,
                        "balance": None,
                        "page": page_idx,
                        "ref": None,
                    }

                if current_txn is not None:
                    for w in line:
                        col = match_column(float(w["x0"]), float(w["x1"]), SEABANK_COLUMNS)
                        text = w["text"]

                        if col == "description":
                            current_txn["description_words"].append(text)
                        elif col == "keluar":
                            try:
                                amt = parse_amount(text)
                                if amt > 0:
                                    amt = -amt
                                current_txn["amount"] = amt
                            except Exception:
                                pass
                        elif col == "masuk":
                            try:
                                current_txn["amount"] = abs(parse_amount(text))
                            except Exception:
                                pass
                        elif col == "saldo":
                            try:
                                current_txn["balance"] = parse_amount(text)
                            except Exception:
                                pass

            flush_txn()

    # Mandatory running balance check
    check_running_balance(
        raw_rows_for_balance,
        initial_balance=opening_balance if opening_balance_found else None,
    )

    if transactions:
        p_start = format_wib(period_start_dt) if period_start_dt else transactions[0].posted_at
        p_end = format_wib(period_end_dt) if period_end_dt else transactions[-1].posted_at
        if not opening_balance_found:
            opening_balance = transactions[0].balance - transactions[0].amount
        if not closing_balance_found:
            closing_balance = transactions[-1].balance
    else:
        p_start = format_wib(period_start_dt) if period_start_dt else format_wib(datetime.now(WIB))
        p_end = format_wib(period_end_dt) if period_end_dt else p_start

    return StatementOutput(
        account=AccountInfo(
            provider="seabank",
            account_no=account_no,
            account_name=account_name,
        ),
        period_start=p_start,
        period_end=p_end,
        opening_balance=opening_balance,
        closing_balance=closing_balance,
        transactions=transactions,
    )
