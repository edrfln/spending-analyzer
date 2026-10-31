from pathlib import Path

import pytest
from reportlab.lib.pagesizes import A4
from reportlab.pdfgen import canvas

from statement_parsers.common.balance import BalanceCheckError
from statement_parsers.saqu import parse_saqu

PRIVATE_SAQU = Path(__file__).resolve().parents[2] / "testdata" / "private" / "saqu.pdf"


def _write_saqu_pdf(path: Path, utama_closing: str = "Rp1.100.000", password: str | None = None) -> None:
    """Fake Bank Saqu statement laid out like the real one (fake names and numbers)."""
    c = canvas.Canvas(str(path), pagesize=A4, encrypt=password)
    height = A4[1]
    y = height - 30

    def text(x: float, s: str) -> None:
        c.drawString(x, y, s)

    def row(date: str, kind: str, desc: str, amount: str) -> None:
        nonlocal y
        text(70, date)
        text(145, kind)
        if desc:
            text(235, desc)
        c.drawRightString(540, y, amount)
        y -= 15

    def ref(value: str) -> None:
        nonlocal y
        text(235, f"Ref:{value}")
        y -= 15

    c.setFont("Helvetica", 9)
    text(295, "1 Januari 2026 - 31 Januari 2026")
    y -= 25
    text(295, "Nama nasabah: JANE DOE")
    y -= 20
    text(295, "Halaman : 01dari01")
    y -= 40

    text(70, "SAKU UTAMA (TABUNGAN UTAMA)")
    y -= 15
    text(70, "Nomor rekening : 10000000001")
    y -= 15
    text(70, "Tanggal Transaksi")
    text(145, "Tipe")
    text(235, "Deskripsi Transaksi")
    text(516, "Jumlah")
    y -= 18
    row("1 Januari 2026", "Dana Awal", "", "Rp100.000")
    row("25 Januari 2026", "Dana Masuk", "BANK MEGA - CONTOH EMPLOYER PT -", "+Rp5.000.000")
    ref("FT26025AAAAA")
    row("25 Januari 2026", "Transfer Keluar", "PT. BANK DIGITAL BCA - JANE DOE - 001234567890", "-Rp4.000.000")
    ref("FT26025BBBBB")
    row("31 Januari 2026", "Dana Akhir", "", utama_closing)
    y -= 20

    text(70, "BOOSTER (SAKU BOOSTER)")
    y -= 15
    text(70, "Tanggal Transaksi")
    text(145, "Tipe")
    text(235, "Deskripsi Transaksi")
    text(516, "Jumlah")
    y -= 18
    row("1 Januari 2026", "Dana Awal", "", "Rp20.000")
    row("31 Januari 2026", "Bunga", "Bunga Tabungan", "+Rp150")
    ref("AAACT26031AAAA")
    # Printed closing is Rp1 above opening + rows: Saqu rounds interest to whole rupiah.
    row("31 Januari 2026", "Dana Akhir", "", "Rp20.151")

    c.save()


def test_parse_saqu(tmp_path):
    pdf = tmp_path / "saqu.pdf"
    _write_saqu_pdf(pdf)

    res = parse_saqu(str(pdf))
    assert res.account.provider == "saqu"
    assert res.account.account_no == "10000000001"
    assert res.period_start.startswith("2026-01-01")
    assert res.period_end.startswith("2026-01-31")
    assert res.opening_balance == 12000000  # Rp100.000 + Rp20.000, both pockets

    assert len(res.transactions) == 3
    salary, transfer, interest = res.transactions
    assert salary.amount == 500000000
    assert salary.description == "Dana Masuk | BANK MEGA - CONTOH EMPLOYER PT -"
    assert salary.counterparty_name == "CONTOH EMPLOYER PT"
    assert salary.counterparty_bank == "BANK MEGA"
    assert salary.counterparty_account is None
    assert salary.ref == "FT26025AAAAA"

    assert transfer.amount == -400000000
    assert transfer.counterparty_name == "JANE DOE"
    assert transfer.counterparty_account == "001234567890"

    assert interest.amount == 15000
    assert interest.description == "Bunga | Bunga Tabungan"

    # Running balance spans both pockets and closes on the computed total.
    assert interest.balance == res.opening_balance + 500000000 - 400000000 + 15000
    assert res.closing_balance == interest.balance


def test_saqu_tampered_amount_fails_balance_check(tmp_path):
    pdf = tmp_path / "saqu_tampered.pdf"
    _write_saqu_pdf(pdf, utama_closing="Rp1.200.000")
    with pytest.raises(BalanceCheckError):
        parse_saqu(str(pdf))


def test_saqu_password_protected(tmp_path):
    pdf = tmp_path / "saqu_locked.pdf"
    _write_saqu_pdf(pdf, password="fake-secret")

    with pytest.raises(Exception):
        parse_saqu(str(pdf))
    with pytest.raises(Exception):
        parse_saqu(str(pdf), password="wrong")

    res = parse_saqu(str(pdf), password="fake-secret")
    assert len(res.transactions) == 3


def test_saqu_private():
    if not PRIVATE_SAQU.exists():
        pytest.skip("private Saqu statement not present")
    res = parse_saqu(str(PRIVATE_SAQU))
    assert res.account.provider == "saqu"
    assert len(res.transactions) > 0
