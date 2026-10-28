import argparse
import json
import sys
import pdfplumber

from statement_parsers.common.balance import BalanceCheckError
from statement_parsers.jago import parse_jago
from statement_parsers.seabank import parse_seabank
from statement_parsers.gopay import parse_gopay


def detect_bank(file_path: str) -> str:
    """Detects bank provider by inspecting the first page text."""
    try:
        with pdfplumber.open(file_path) as pdf:
            if not pdf.pages:
                raise ValueError("PDF has no pages")
            first_page_text = (pdf.pages[0].extract_text() or "").lower()

            if "jago" in first_page_text or "kantong utama" in first_page_text:
                return "jago"
            if "seabank" in first_page_text or "rekening koran" in first_page_text:
                return "seabank"
            if "gopay" in first_page_text:
                return "gopay"
    except Exception as e:
        raise ValueError(f"Failed to inspect PDF for bank auto-detection: {e}")

    raise ValueError("Could not automatically detect bank provider from file contents")


def main() -> None:
    parser = argparse.ArgumentParser(
        description="Extract transactions from bank statement PDFs"
    )
    parser.add_argument(
        "--bank",
        choices=["auto", "jago", "seabank", "gopay"],
        default="auto",
        help="Bank statement format (default: auto)",
    )
    parser.add_argument(
        "file",
        help="Path to statement PDF file",
    )

    args = parser.parse_args()

    try:
        bank = args.bank
        if bank == "auto":
            bank = detect_bank(args.file)

        if bank == "jago":
            result = parse_jago(args.file)
        elif bank == "seabank":
            result = parse_seabank(args.file)
        elif bank == "gopay":
            result = parse_gopay(args.file)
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
    except NotImplementedError as nie:
        sys.stderr.write(f"Not implemented: {nie}\n")
        sys.exit(1)
    except Exception as e:
        sys.stderr.write(f"Error parsing statement: {e}\n")
        sys.exit(1)


if __name__ == "__main__":
    main()
