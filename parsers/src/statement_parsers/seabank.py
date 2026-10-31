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

            # A transaction is a block of text around its date line: a title above it (the
            # merchant or sender), the date line itself with the amounts, and a subtitle below
            # (the kind of transaction, or a bank and account number). So a text line belongs
            # to the nearest date line, not to the one before it.
            anchors: list[dict[str, Any]] = []
            text_lines: list[tuple[float, list[dict[str, Any]]]] = []
            # The account summary above the table also has dates and text; only the lines after
            # the "TANGGAL ... SALDO AKHIR" column header belong to transactions.
            table_started = False

            for line in lines:
                line_text = " ".join(w["text"] for w in line)
                lower = line_text.lower()

                # The deposit-interest summary and the terms follow the table; their numbers
                # ("TOTAL BUNGA: 0") are not transactions.
                if any(marker in lower for marker in END_OF_TABLE_MARKERS):
                    break

                if "tanggal" in lower and "saldo akhir" in lower:
                    table_started = True
                    continue

                if any(hdr in lower for hdr in ["saldo awal", "saldo akhir", "transaksi masuk", "transaksi keluar", "rekening koran", "halaman", "page"]):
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

                if not table_started:
                    continue

                top = min(float(w["top"]) for w in line)
                first_col = match_column(float(line[0]["x0"]), float(line[0]["x1"]), SEABANK_COLUMNS)
                date_match = DATE_SEABANK_PATTERN.match(line_text)

                if first_col == "date" and date_match:
                    anchors.append({"top": top, "line": line, "date": date_match, "extra": []})
                elif first_col == "description":
                    text_lines.append((top, line))

            for top, line in text_lines:
                if anchors:
                    min(anchors, key=lambda a: abs(a["top"] - top))["extra"].append((top, line))

            for anchor in anchors:
                date_match = anchor["date"]
                dt = datetime(statement_year, parse_month(date_match.group(2)), int(date_match.group(1)), 0, 0, 0, tzinfo=WIB)

                amount: int | None = None
                balance: int | None = None
                for w in anchor["line"]:
                    col = match_column(float(w["x0"]), float(w["x1"]), SEABANK_COLUMNS)
                    try:
                        if col == "keluar":
                            amount = -abs(parse_amount(w["text"]))
                        elif col == "masuk":
                            amount = abs(parse_amount(w["text"]))
                        elif col == "saldo":
                            balance = parse_amount(w["text"])
                    except Exception:
                        pass
                if amount is None or balance is None:
                    continue

                block = sorted([(anchor["top"], anchor["line"])] + anchor["extra"], key=lambda item: item[0])
                desc_parts = []
                for _, block_line in block:
                    desc_parts.extend(
                        w["text"] for w in block_line
                        if match_column(float(w["x0"]), float(w["x1"]), SEABANK_COLUMNS) == "description"
                    )
                desc = " ".join(desc_parts).strip()

                counterparty_bank = None
                counterparty_account = None
                bank_match = re.search(r"(BCA Digital|SeaBank|Jago|BCA|Mandiri|BRI|BNI|GoPay|ShopeePay|SpayLater|Indodana)\s*(\d+)?", desc, re.IGNORECASE)
                if bank_match:
                    counterparty_bank = bank_match.group(1)
                    if bank_match.group(2):
                        counterparty_account = bank_match.group(2)

                row_counter += 1
                transactions.append(Transaction(
                    posted_at=format_wib(dt),
                    amount=amount,
                    balance=balance,
                    description=desc,
                    counterparty_bank=counterparty_bank,
                    counterparty_account=counterparty_account,
                    type="expense" if amount < 0 else "income",
                ))
                raw_rows_for_balance.append({
                    "amount": amount,
                    "balance": balance,
                    "page": page_idx,
                    "row": row_counter,
                })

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
