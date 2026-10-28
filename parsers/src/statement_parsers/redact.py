import argparse
import csv
import io
import re
import sys


def redact_text(text: str, name_repl: str = "JOHN DOE", acct_repl: str = "9999999999") -> str:
    """Replaces owner names, account numbers, and phone numbers in text."""
    # Redact known names
    t = re.sub(r"(?i)john\s+doe", name_repl, text)
    # Redact 10-16 digit account numbers or reference IDs
    t = re.sub(r"\b\d{10,16}\b", acct_repl, t)
    # Redact Indonesian phone numbers (08...)
    t = re.sub(r"\b08\d{8,11}\b", "081234567890", t)
    return t


def redact_csv(input_path: str, output_path: str) -> None:
    """Reads a Blu CSV, redacts personal details while preserving all amounts, dates, and balances."""
    ref_map: dict[str, str] = {}
    ref_counter = 1000

    with open(input_path, "r", encoding="utf-8-sig") as f:
        reader = csv.reader(f)
        rows = list(reader)

    redacted_rows = []
    for row in rows:
        if not row:
            redacted_rows.append(row)
            continue

        new_row = list(row)
        for i, cell in enumerate(new_row):
            # Check if this cell contains pipes (|) with refs
            if "|" in cell:
                parts = [p.strip() for p in cell.split("|")]
                for p_idx, part in enumerate(parts):
                    # Redact owner name
                    part = re.sub(r"(?i)john\s+doe", "JOHN DOE", part)
                    # Redact account numbers
                    part = re.sub(r"\b009876543210\b", "9999999999", part)
                    # Redact phone numbers
                    part = re.sub(r"\b08\d{8,11}\b", "081234567890", part)

                    # Preserve ref correlation for fees
                    ref_match = re.search(r"\b\d{16,20}\b", part)
                    if ref_match:
                        raw_ref = ref_match.group(0)
                        if raw_ref not in ref_map:
                            ref_counter += 1
                            ref_map[raw_ref] = f"REF{ref_counter:06d}"
                        part = part.replace(raw_ref, ref_map[raw_ref])

                    parts[p_idx] = part
                new_row[i] = " | ".join(parts)
            else:
                new_row[i] = redact_text(cell)

        redacted_rows.append(new_row)

    with open(output_path, "w", encoding="utf-8", newline="") as f:
        writer = csv.writer(f)
        writer.writerows(redacted_rows)


def main() -> None:
    parser = argparse.ArgumentParser(description="Redact bank statements for golden tests")
    parser.add_argument("input", help="Input statement file path")
    parser.add_argument("output", help="Output redacted file path")
    args = parser.parse_args()

    if args.input.endswith(".csv"):
        redact_csv(args.input, args.output)
        print(f"Redacted CSV written to {args.output}")
    else:
        print("For PDFs, use PDF generator or text redaction.")


if __name__ == "__main__":
    main()
