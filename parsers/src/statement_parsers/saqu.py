import re
from datetime import datetime
from typing import Any

import pdfplumber

from statement_parsers.common.amounts import parse_amount
from statement_parsers.common.balance import BalanceCheckError
from statement_parsers.common.months import parse_month, WIB, format_wib
from statement_parsers.common.rows import cluster_words_into_lines, match_column
from statement_parsers.models import AccountInfo, StatementOutput, Transaction

# Column ranges on the transaction tables; refined per page from the header row.
DEFAULT_COLUMNS = {
    "date": (60.0, 140.0),
    "type": (140.0, 230.0),
    "description": (230.0, 480.0),
    "amount": (480.0, 570.0),
}

# Rp1 in minor units: the most a printed whole-rupiah amount can be off by.
ROUNDING_PER_ROW = 100

DATE_PATTERN = re.compile(r"^(\d{1,2})\s+([A-Za-z]+)\s+(\d{4})$")
PERIOD_PATTERN = re.compile(r"(\d{1,2}\s+[A-Za-z]+\s+\d{4})\s*-\s*(\d{1,2}\s+[A-Za-z]+\s+\d{4})")
ACCOUNT_NO_PATTERN = re.compile(r"Nomor rekening\s*:\s*(\d+)", re.IGNORECASE)
# Pocket headings, e.g. "SAKU UTAMA (TABUNGAN UTAMA)", "BOOSTER (SAKU BOOSTER)".
SECTION_PATTERN = re.compile(r"^[A-Z][A-Z ]+\((?:SAKU|TABUNGAN) [A-Z ]+\)$")


def _parse_date(text: str) -> datetime | None:
    m = DATE_PATTERN.match(text.strip())
    if not m:
        return None
    day, month, year = int(m.group(1)), parse_month(m.group(2)), int(m.group(3))
    return datetime(year, month, day, tzinfo=WIB)


def _columns_from_header(line: list[dict[str, Any]]) -> dict[str, tuple[float, float]] | None:
    """Derives column ranges from a 'Tanggal Transaksi | Tipe | Deskripsi Transaksi | Jumlah' header."""
    x = {w["text"].lower(): float(w["x0"]) for w in line}
    if not {"tanggal", "tipe", "deskripsi", "jumlah"} <= x.keys():
        return None
    return {
        "date": (x["tanggal"] - 10, x["tipe"] - 2),
        "type": (x["tipe"] - 2, x["deskripsi"] - 2),
        "description": (x["deskripsi"] - 2, x["jumlah"] - 40),
        "amount": (x["jumlah"] - 40, x["jumlah"] + 80),
    }


def _split_counterparty(description: str) -> tuple[str | None, str | None, str | None]:
    """'BANK MEGA - EMPLOYER NAME - 1234567' -> (name, bank, account)."""
    parts = [p.strip() for p in description.split(" - ")]
    if len(parts) < 2 or not parts[0]:
        return None, None, None
    bank = parts[0]
    name = parts[1].rstrip(" -").strip() or None
    account = None
    if len(parts) >= 3:
        digits = re.sub(r"\D", "", parts[2])
        account = digits or None
    return name, bank, account


def parse_saqu(pdf_path: str, password: str | None = None) -> StatementOutput:
    """
    Parses a Bank Saqu e-statement. A statement holds several pockets ("saku": Utama,
    Booster, Gajian, ...), each with an opening ("Dana Awal") and closing ("Dana Akhir")
    balance but no per-row balance. The pockets are combined into one account: the running
    balance starts at the sum of the pocket openings, and every pocket must satisfy
    opening + its transactions == closing.
    """
    account_no: str | None = None
    period_start: datetime | None = None
    period_end: datetime | None = None

    transactions: list[dict[str, Any]] = []
    sections: list[dict[str, Any]] = []
    section: dict[str, Any] | None = None
    columns = dict(DEFAULT_COLUMNS)

    with pdfplumber.open(pdf_path, password=password or "") as pdf:
        for page_idx, page in enumerate(pdf.pages, start=1):
            lines = cluster_words_into_lines(page.extract_words())
            for line_idx, line in enumerate(lines, start=1):
                text = " ".join(w["text"] for w in line).strip()

                if period_start is None:
                    pm = PERIOD_PATTERN.search(text)
                    if pm:
                        period_start = _parse_date(pm.group(1))
                        period_end = _parse_date(pm.group(2))

                if SECTION_PATTERN.match(text):
                    # Deposito tables use a different layout and carry no account transactions.
                    is_deposit = "DEPOSITO" in text
                    section = None if is_deposit else {"name": text, "opening": None, "closing": None, "amounts": [], "page": page_idx, "row": line_idx}
                    if section is not None:
                        sections.append(section)
                    continue

                if section is None:
                    continue

                am = ACCOUNT_NO_PATTERN.search(text)
                if am:
                    if account_no is None and "UTAMA" in section["name"]:
                        account_no = am.group(1)
                    continue

                header_cols = _columns_from_header(line)
                if header_cols:
                    columns = header_cols
                    continue

                cells: dict[str, list[str]] = {k: [] for k in columns}
                for w in line:
                    col = match_column(float(w["x0"]), float(w["x1"]), columns)
                    if col:
                        cells[col].append(w["text"])
                date_text = " ".join(cells["date"])
                tx_type = " ".join(cells["type"]).strip()
                description = " ".join(cells["description"]).strip()
                amount_text = " ".join(cells["amount"]).strip()
                posted = _parse_date(date_text)

                if posted is None:
                    # Continuation line: "Ref:..." or a wrapped description.
                    if transactions and transactions[-1]["section"] is section and description:
                        last = transactions[-1]
                        if description.lower().startswith("ref:"):
                            last["ref"] = description.split(":", 1)[1].strip() or None
                        elif last["ref"] is None:
                            last["description"] = f"{last['description']} {description}".strip()
                    continue

                if not amount_text:
                    continue
                amount = parse_amount(amount_text)

                if tx_type.lower() == "dana awal":
                    section["opening"] = amount
                    continue
                if tx_type.lower() == "dana akhir":
                    section["closing"] = amount
                    continue

                section["amounts"].append(amount)
                transactions.append({
                    "section": section,
                    "posted_at": posted,
                    "amount": amount,
                    "type": tx_type,
                    "description": description,
                    "ref": None,
                    "page": page_idx,
                    "row": line_idx,
                })

    if period_start is None or period_end is None:
        raise ValueError("Saqu statement period not found")
    if not sections:
        raise ValueError("No Saqu pocket tables found")

    # Every pocket must reconcile on its own. Saqu prints whole rupiah while interest is
    # computed with decimals, so printed figures may disagree by Rp1 per row; anything
    # larger (a missing or altered row) is rejected.
    for s in sections:
        if s["opening"] is None or s["closing"] is None:
            raise ValueError(f"Opening or closing balance missing for {s['name']}")
        expected = s["opening"] + sum(s["amounts"])
        tolerance = ROUNDING_PER_ROW * len(s["amounts"])
        if abs(expected - s["closing"]) > tolerance:
            raise BalanceCheckError(
                page=s["page"],
                row=s["row"],
                prev_balance=s["opening"],
                amount=sum(s["amounts"]),
                actual_balance=s["closing"],
                expected_balance=expected,
            )

    opening = sum(s["opening"] for s in sections)
    balance = opening
    out: list[Transaction] = []
    for t in transactions:
        balance += t["amount"]
        name, bank, account = _split_counterparty(t["description"])
        out.append(Transaction(
            posted_at=format_wib(t["posted_at"]),
            amount=t["amount"],
            balance=balance,
            description=f"{t['type']} | {t['description']}" if t["description"] else t["type"],
            counterparty_name=name,
            counterparty_bank=bank,
            counterparty_account=account,
            ref=t["ref"],
            type="income" if t["amount"] > 0 else "expense",
        ))

    return StatementOutput(
        account=AccountInfo(provider="saqu", account_no=account_no, account_name="Bank Saqu"),
        period_start=format_wib(period_start),
        period_end=format_wib(period_end.replace(hour=23, minute=59, second=59)),
        opening_balance=opening,
        # Computed rather than printed, so opening + transactions == closing holds exactly
        # despite the per-row rounding allowed above.
        closing_balance=balance,
        transactions=out,
    )
