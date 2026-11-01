from pathlib import Path

import pytest

from bca_fixture import PAGE_1, PAGE_2, SUMMARY, write_bca_pdf
from statement_parsers.cli import detect_bank
from statement_parsers.common.balance import BalanceCheckError
from statement_parsers.bca import parse_bca

PRIVATE_BCA = Path(__file__).resolve().parents[2] / "testdata" / "private" / "bca.pdf"
GOLDEN_BCA = Path(__file__).parent / "golden" / "bca_sample.pdf"


def test_parse_bca(tmp_path):
    pdf = tmp_path / "bca.pdf"
    write_bca_pdf(pdf)

    assert detect_bank(str(pdf)) == "bca"
    res = parse_bca(str(pdf))
    assert res.account.provider == "bca"
    assert res.account.account_no == "1234567890"
    assert res.period_start.startswith("2026-12-01")
    assert res.period_end.startswith("2026-12-31T23:59:59")
    assert res.opening_balance == 150000000
    assert res.closing_balance == 324123456

    assert len(res.transactions) == 5
    transfer_in, va_payment, fee, interest, atm = res.transactions

    assert transfer_in.amount == 200000000
    # Balance not printed on this row; it is computed.
    assert transfer_in.balance == 350000000
    assert transfer_in.posted_at.startswith("2026-12-02")
    assert transfer_in.description == "BI-FAST CR | BIF TRANSFER DR | Jago | JANE DOE"
    assert transfer_in.counterparty_name == "JANE DOE"
    assert transfer_in.counterparty_bank == "Jago"
    assert transfer_in.type == "income"

    assert va_payment.amount == -15000000
    assert va_payment.balance == 335000000
    assert va_payment.description == "TRSF E-BANKING DB | 0112/FTFVA/WS95001 | 12345/CONTOH PAYEE | 8800123456"
    assert va_payment.counterparty_name == "CONTOH PAYEE"
    assert va_payment.counterparty_account == "8800123456"
    assert va_payment.ref == "0112/FTFVA/WS95001"
    assert va_payment.type == "expense"

    assert fee.amount == -1000000
    assert fee.description == "BIAYA ADM"
    assert fee.counterparty_name is None

    assert interest.amount == 123456

    # "PEND" rows are booked after the cut-off; dated at the end of the period.
    assert atm.posted_at.startswith("2026-12-31")
    assert atm.amount == -10000000
    assert atm.description == "TARIKAN ATM | CONTOH ATM"


def test_bca_golden_sample():
    res = parse_bca(str(GOLDEN_BCA))
    assert len(res.transactions) == 5
    assert res.closing_balance == 324123456


def test_bca_tampered_printed_balance_fails(tmp_path):
    pdf = tmp_path / "bca.pdf"
    page_1 = [*PAGE_1[:2], (*PAGE_1[2][:5], "3,345,000.00")]
    write_bca_pdf(pdf, pages=(page_1, PAGE_2))
    with pytest.raises(BalanceCheckError):
        parse_bca(str(pdf))


def test_bca_tampered_amount_without_balance_fails(tmp_path):
    # The first row prints no balance, so only the summary totals can catch this.
    pdf = tmp_path / "bca.pdf"
    page_1 = [(*PAGE_1[0][:3], "2,100,000.00", *PAGE_1[0][4:]), *PAGE_1[1:]]
    write_bca_pdf(pdf, pages=(page_1, PAGE_2))
    with pytest.raises(BalanceCheckError):
        parse_bca(str(pdf))


def test_bca_row_count_mismatch_fails(tmp_path):
    pdf = tmp_path / "bca.pdf"
    summary = [SUMMARY[0], ("MUTASI CR", "2,001,234.56", "3"), *SUMMARY[2:]]
    write_bca_pdf(pdf, summary=summary)
    with pytest.raises(BalanceCheckError):
        parse_bca(str(pdf))


def test_bca_missing_summary_fails(tmp_path):
    pdf = tmp_path / "bca.pdf"
    write_bca_pdf(pdf, summary=[])
    with pytest.raises(ValueError):
        parse_bca(str(pdf))


def test_bca_private():
    if not PRIVATE_BCA.exists():
        pytest.skip("private BCA statement not present")
    res = parse_bca(str(PRIVATE_BCA))
    assert res.account.provider == "bca"
    assert len(res.transactions) > 0
