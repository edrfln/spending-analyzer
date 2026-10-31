from pathlib import Path

import pytest

from statement_parsers.cli import detect_bank
from statement_parsers.common.balance import BalanceCheckError
from statement_parsers.gopay import parse_gopay
from gopay_fixture import ROWS, write_gopay_pdf

PRIVATE_GOPAY = Path(__file__).resolve().parents[2] / "testdata" / "private" / "gopay.pdf"


def test_parse_gopay_keeps_only_gopay_funded_rupiah_rows(tmp_path):
    pdf = tmp_path / "gopay.pdf"
    write_gopay_pdf(pdf)

    res = parse_gopay(str(pdf))
    assert res.account.provider == "gopay"
    assert res.account.account_no == "081200000001"  # +62 form normalised to the local number
    assert res.period_start.startswith("2026-09-01")
    assert res.period_end.startswith("2026-09-30")
    assert res.opening_balance == 0

    # Two rows paid with GoPay Later; the two Jago-funded rows, the Jago-funded transfer in and
    # the coin reward are left out and counted.
    assert res.excluded_rows == 4
    assert len(res.transactions) == 2
    kept, later = res.transactions
    assert kept.posted_at == "2026-09-22T16:26:00+07:00"
    assert kept.amount == -4840000
    assert kept.description == "Warung Contoh, Jalan Contoh, Kota Contoh"
    assert kept.ref == "0220260922CCCC3333z3ID"
    assert kept.type == "expense"
    assert later.amount == -3510000
    assert later.description == "Kedai Contoh"

    assert kept.balance == -4840000
    assert later.balance == -8350000
    assert res.closing_balance == later.balance


def test_gopay_totals_mismatch_fails_check(tmp_path):
    pdf = tmp_path / "gopay_income.pdf"
    write_gopay_pdf(pdf, totals="22 100 Rp9.000 Rp144.900")
    with pytest.raises(BalanceCheckError):
        parse_gopay(str(pdf))

    pdf = tmp_path / "gopay_spend.pdf"
    write_gopay_pdf(pdf, totals="22 100 Rp8.000 Rp120.000")
    with pytest.raises(BalanceCheckError):
        parse_gopay(str(pdf))


def test_gopay_spending_may_be_net_of_coins_used(tmp_path):
    # Rows sum to Rp145.000; the statement prints Rp144.900 after the 100 coins used, or the
    # full Rp145.000 when coins are not netted. Both are accepted.
    for spend in ("Rp144.900", "Rp145.000"):
        pdf = tmp_path / f"gopay_{spend}.pdf"
        write_gopay_pdf(pdf, totals=f"22 100 Rp8.000 {spend}")
        assert len(parse_gopay(str(pdf)).transactions) == 2


def test_gopay_with_nothing_to_import_is_rejected(tmp_path):
    pdf = tmp_path / "gopay_all_jago.pdf"
    jago_only = [r for r in ROWS if "Jago" in r[4][0] and r[5].startswith("-")]
    write_gopay_pdf(pdf, rows=jago_only, totals="0 0 Rp0 Rp61.500")
    with pytest.raises(ValueError, match="nothing to import"):
        parse_gopay(str(pdf))


def test_detect_bank_prefers_gopay_over_the_bank_named_in_its_rows(tmp_path):
    pdf = tmp_path / "gopay.pdf"
    write_gopay_pdf(pdf)
    assert detect_bank(str(pdf)) == "gopay"


@pytest.mark.skipif(not PRIVATE_GOPAY.exists(), reason="private GoPay statement not available")
def test_parse_private_gopay_statement():
    res = parse_gopay(str(PRIVATE_GOPAY))
    assert res.account.provider == "gopay"
    assert res.transactions
    assert res.excluded_rows > 0
    assert res.closing_balance == sum(t.amount for t in res.transactions)
