import glob
from pathlib import Path
import pytest

from statement_parsers.seabank import parse_seabank
from statement_parsers.common.balance import BalanceCheckError, check_running_balance

GOLDEN_DIR = Path(__file__).parent / "golden"


def test_parse_seabank_golden():
    pdf_path = GOLDEN_DIR / "seabank_sample.pdf"
    assert pdf_path.exists(), f"Missing golden file: {pdf_path}"

    res = parse_seabank(str(pdf_path))
    assert res.account.provider == "seabank"
    assert res.account.account_no == "9012345678"
    assert res.account.account_name == "JANE DOE"

    assert len(res.transactions) == 4

    # Row 1: Inbound transfer from Blu
    t1 = res.transactions[0]
    assert t1.amount == 200000000
    assert t1.balance == 700000000
    assert t1.counterparty_bank == "BCA Digital"
    assert t1.counterparty_account == "001122334455"

    # Row 2: SpayLater payment
    t2 = res.transactions[1]
    assert t2.amount == -150000000
    assert t2.balance == 550000000
    assert t2.counterparty_bank == "SpayLater"

    # Row 3: Indodana payment
    t3 = res.transactions[2]
    assert t3.amount == -155000000
    assert t3.balance == 395000000
    assert t3.counterparty_bank == "Indodana"

    # Row 4: Interest
    t4 = res.transactions[3]
    assert t4.amount == 50000000
    assert t4.balance == 445000000


def test_seabank_tamper_balance():
    # Simulate tampering amount on row 3
    tampered_rows = [
        {"amount": 200000000, "balance": 700000000, "page": 1, "row": 1},
        {"amount": -150000000, "balance": 550000000, "page": 1, "row": 2},
        {"amount": -200000000, "balance": 395000000, "page": 1, "row": 3},  # 550M - 200M != 395M
    ]
    with pytest.raises(BalanceCheckError) as exc_info:
        check_running_balance(tampered_rows)

    err = exc_info.value
    assert err.row == 3
    assert err.page == 1
    assert err.actual_balance == 395000000
    assert err.expected_balance == 350000000


def test_seabank_tamper_row1_zero_balance():
    # Tampering Row 1 with initial_balance=0 must fail on Row 1
    tampered_rows = [
        {"amount": 100000000, "balance": 200000000, "page": 1, "row": 1},
    ]
    with pytest.raises(BalanceCheckError) as exc_info:
        check_running_balance(tampered_rows, initial_balance=0)

    err = exc_info.value
    assert err.row == 1
    assert err.page == 1
    assert err.prev_balance == 0
    assert err.expected_balance == 100000000
    assert err.actual_balance == 200000000


def test_seabank_private():
    private_files = list(glob.glob(str(GOLDEN_DIR / "private" / "*seabank*.pdf")))
    for pf in private_files:
        res = parse_seabank(pf)
        assert res.account.provider == "seabank"
        assert len(res.transactions) > 0


def _write_seabank_with_deposit_summary(path: Path) -> None:
    """Fake statement shaped like the real e-statement: the transaction table is followed by a
    deposit-interest summary whose "TOTAL BUNGA: 0" must not be read as a transaction."""
    from reportlab.lib.pagesizes import letter
    from reportlab.pdfgen import canvas

    c = canvas.Canvas(str(path), pagesize=letter)
    c.setFont("Helvetica", 9)
    c.drawString(30, 750, "REKENING KORAN")
    c.drawString(30, 735, "01 SEP 2026 sampai 30 SEP 2026")
    c.drawString(30, 720, "NO. REKENING SEABANK: 9012345678")
    c.drawString(30, 690, "TABUNGAN - RINCIAN TRANSAKSI")
    c.drawString(30, 675, "TANGGAL")
    c.drawString(300, 675, "KELUAR (IDR)")
    c.drawString(400, 675, "MASUK (IDR)")
    c.drawString(500, 675, "SALDO AKHIR (IDR)")

    c.drawString(30, 650, "05 SEP")
    c.drawString(90, 650, "Pembayaran")
    c.drawString(300, 650, "1.500")
    c.drawString(500, 650, "98.500")
    c.drawString(30, 620, "30 SEP")
    c.drawString(90, 620, "Bunga Tabungan")
    c.drawString(400, 620, "12")
    c.drawString(500, 620, "98.512")

    c.drawString(30, 580, "DEPOSITO - RINCIAN BUNGA & PAJAK")
    c.drawString(30, 565, "TIDAK ADA TRANSAKSI")
    c.drawString(30, 550, "TOTAL BUNGA:")
    c.drawString(500, 550, "0")
    c.save()


def test_seabank_ignores_deposit_summary_after_the_transactions(tmp_path):
    pdf = tmp_path / "seabank_deposit.pdf"
    _write_seabank_with_deposit_summary(pdf)

    res = parse_seabank(str(pdf))
    assert len(res.transactions) == 2
    last = res.transactions[-1]
    assert last.amount == 1200  # Rp12 interest, not overwritten by the summary's 0
    assert last.balance == 9851200
    assert res.closing_balance == 9851200
