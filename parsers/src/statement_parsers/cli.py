import argparse
import json
import os
import sys
import pdfplumber

from statement_parsers.common.balance import BalanceCheckError
from statement_parsers.jago import parse_jago
from statement_parsers.seabank import parse_seabank
from statement_parsers.gopay import parse_gopay
from statement_parsers.saqu import parse_saqu
from statement_parsers.bca import parse_bca

# Password for encrypted statements, passed by environment so it never shows in the
# process list.
PASSWORD_ENV = "STATEMENT_PDF_PASSWORD"


def detect_bank(file_path: str, password: str | None = None) -> str:
    """Detects bank provider by inspecting the first page text."""
    try:
        with pdfplumber.open(file_path, password=password or "") as pdf:
            if not pdf.pages:
                raise ValueError("PDF has no pages")
            first_page_text = (pdf.pages[0].extract_text() or "").lower()

            # Checked first: GoPay rows name the paying bank, so "jago" appears in its text too.
            if "metode pembayaran" in first_page_text and "id transaksi" in first_page_text:
                return "gopay"
            # Checked before Jago: a BCA row can name a Jago account. The table header
            # "TANGGAL KETERANGAN CBG MUTASI SALDO" is BCA's own.
            if "keterangan" in first_page_text and "cbg" in first_page_text and "mutasi" in first_page_text:
                return "bca"
            if "jago" in first_page_text or "kantong utama" in first_page_text:
                return "jago"
            if "seabank" in first_page_text or "rekening koran" in first_page_text:
                return "seabank"
            if "bank saqu" in first_page_text or "saku utama" in first_page_text:
                return "saqu"
            if "gopay" in first_page_text:
                return "gopay"
    except pdfplumber.utils.exceptions.PdfminerException:
        raise  # encrypted file: main() reports PASSWORD_REQUIRED
    except Exception as e:
        raise ValueError(f"Failed to inspect PDF for bank auto-detection: {e}")

    raise ValueError("Could not automatically detect bank provider from file contents")


def main() -> None:
    parser = argparse.ArgumentParser(
        description="Extract transactions from bank statement PDFs"
    )
    parser.add_argument(
        "--bank",
        choices=["auto", "jago", "seabank", "gopay", "saqu", "bca"],
        default="auto",
        help="Bank statement format (default: auto)",
    )
    parser.add_argument(
        "file",
        help="Path to statement PDF file",
    )

    args = parser.parse_args()

    try:
        password = os.environ.get(PASSWORD_ENV) or None
        bank = args.bank
        if bank == "auto":
            bank = detect_bank(args.file, password)

        if bank == "jago":
            result = parse_jago(args.file)
        elif bank == "seabank":
            result = parse_seabank(args.file)
        elif bank == "gopay":
            result = parse_gopay(args.file, password)
        elif bank == "saqu":
            result = parse_saqu(args.file, password)
        elif bank == "bca":
            result = parse_bca(args.file, password)
        else:
            sys.stderr.write(f"Unsupported bank: {bank}\n")
            sys.exit(1)

        # Output JSON to stdout matching schema/statement.schema.json
        print(result.model_dump_json(indent=2))
        sys.exit(0)

    except BalanceCheckError as bce:
        # Exit code 2 specifically for balance check failures
        sys.stderr.write(f"Balance check failure: {bce}\n")
        sys.exit(2)
    except pdfplumber.utils.exceptions.PdfminerException as pe:
        # pdfminer raises this for encrypted files opened without the right password.
        if "password" in repr(pe).lower() or "encrypt" in repr(pe).lower():
            sys.stderr.write("PASSWORD_REQUIRED: statement is password-protected or the password is wrong\n")
            sys.exit(3)
        sys.stderr.write(f"Error parsing statement: {pe}\n")
        sys.exit(1)
    except NotImplementedError as nie:
        sys.stderr.write(f"Not implemented: {nie}\n")
        sys.exit(1)
    except Exception as e:
        sys.stderr.write(f"Error parsing statement: {e}\n")
        sys.exit(1)


if __name__ == "__main__":
    main()
