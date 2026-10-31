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

    # Rows paid with GoPay balance ("Tabungan by Jago"), Coins + Later or Later are kept; the
    # Bank Jago ("Jago") row and the coin reward are left out and counted.
    assert res.excluded_rows == 2
    assert len(res.transactions) == 4
    _, kept, _, later = res.transactions
    assert kept.posted_at == "2026-09-22T16:26:00+07:00"
    assert kept.amount == -4840000
    assert kept.description == "Warung Contoh, Jalan Contoh, Kota Contoh (GoPay Later)"  # Coins + Later
    assert kept.ref == "0220260922CCCC3333z3ID"
    assert kept.type == "expense"
    assert later.amount == -3510000
    assert later.description == "Kedai Contoh (GoPay Later)"

    assert later.balance == -1150000 - 4840000 + 800000 - 3510000
    assert res.closing_balance == later.balance


def test_gopay_returns_bank_funded_payments_as_hints(tmp_path):
    pdf = tmp_path / "gopay.pdf"
    write_gopay_pdf(pdf)

    # Only the Bank Jago payment: GoPay balance, Later and the coin reward are not hints.
    (hint,) = parse_gopay(str(pdf)).payment_hints
    assert hint.merchant == "GoTagihan"
    assert hint.amount == -5000000
    assert hint.posted_at == "2026-09-29T14:55:00+07:00"
    assert hint.ref == "0420260929AAAA1111x1ID"


def test_gopay_with_only_bank_funded_payments_still_returns_hints(tmp_path):
    pdf = tmp_path / "gopay_all_jago.pdf"
    jago_only = [r for r in ROWS if r[4][0] == "Jago"]
    write_gopay_pdf(pdf, rows=jago_only, totals="0 0 Rp0 Rp50.000")
    res = parse_gopay(str(pdf))
    assert res.transactions == []
    assert len(res.payment_hints) == 1


def test_gopay_pocket_top_up_counts_in_both_totals_but_is_not_imported(tmp_path):
    # Moving money to the Simpanan pocket is printed once as +Rp115.000, but the statement
    # totals count it as income and as spending.
    rows = [
        ("28/09/2026", "10:03", ["Toko Contoh"], ["0220260928BBBB2222", "y2ID"], ["Tabungan by Jago"], "-Rp11.500"),
        ("06/09/2026", "15:11", ["Simpanan Top Up"], ["0120260906GGGG7777", "t7ID"], ["Tabungan by Jago"], "Rp115.000"),
    ]
    pdf = tmp_path / "gopay_pocket.pdf"
    write_gopay_pdf(pdf, rows=rows, totals="0 0 Rp115.000 Rp126.500")
    res = parse_gopay(str(pdf))
    assert [t.description for t in res.transactions] == ["Toko Contoh"]
    assert res.excluded_rows == 1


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
        assert len(parse_gopay(str(pdf)).transactions) == 4


def test_gopay_with_nothing_to_import_is_rejected(tmp_path):
    pdf = tmp_path / "gopay_all_jago.pdf"
    coin_only = [r for r in ROWS if r[4] == ["GoPay Coins"]]
    write_gopay_pdf(pdf, rows=coin_only, totals="22 0 Rp0 Rp0")
    with pytest.raises(ValueError, match="Nothing to import"):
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
