import glob
from pathlib import Path
import pytest

from statement_parsers.jago import parse_jago
from statement_parsers.common.balance import BalanceCheckError, check_running_balance

GOLDEN_DIR = Path(__file__).parent / "golden"


def test_parse_jago_golden():
    pdf_path = GOLDEN_DIR / "jago_sample.pdf"
    assert pdf_path.exists(), f"Missing golden file: {pdf_path}"

    res = parse_jago(str(pdf_path))
    assert res.account.provider == "jago"
    assert res.account.account_no == "100234567890"
    assert res.account.account_name == "Kantong Utama"

    assert len(res.transactions) == 4

    # Row 1: Transfer Masuk from Blu
    t1 = res.transactions[0]
    assert t1.amount == 100000000
    assert t1.balance == 100000000
    assert t1.counterparty_bank == "BCA Digital"
    assert t1.counterparty_account == "001122334455"

    # Row 2: GoFood
    t2 = res.transactions[1]
    assert t2.amount == -3980000
    assert t2.balance == 96020000
    assert t2.ref == "#F-29471"
    assert "GO-FOOD" in t2.description

    # Row 3: HTML entity unescaped Domino's
    t3 = res.transactions[2]
    assert t3.amount == -12500000
    assert t3.balance == 83520000
    assert "Domino's Pizza" in t3.description

    # Row 4: Interest
    t4 = res.transactions[3]
    assert t4.amount == 120050
    assert t4.balance == 83640050


def test_jago_tamper_balance():
    # Simulate tampering amount on row 2
    tampered_rows = [
        {"amount": 100000000, "balance": 100000000, "page": 1, "row": 1},
        {"amount": -5000000, "balance": 96020000, "page": 1, "row": 2},  # 100000000 - 5000000 != 96020000
    ]
    with pytest.raises(BalanceCheckError) as exc_info:
        check_running_balance(tampered_rows)

    err = exc_info.value
    assert err.row == 2
    assert err.page == 1
    assert err.actual_balance == 96020000
    assert err.expected_balance == 95000000


def test_jago_tamper_row1_balance():
    # Tampering Row 1 with initial_balance=0 must fail on Row 1
    tampered_rows = [
        {"amount": 50000000, "balance": 100000000, "page": 1, "row": 1},
        {"amount": -3980000, "balance": 96020000, "page": 1, "row": 2},
    ]
    with pytest.raises(BalanceCheckError) as exc_info:
        check_running_balance(tampered_rows, initial_balance=0)

    err = exc_info.value
    assert err.row == 1
    assert err.page == 1
    assert err.prev_balance == 0
    assert err.amount == 50000000
    assert err.expected_balance == 50000000
    assert err.actual_balance == 100000000


def test_jago_private():
    private_files = list(glob.glob(str(GOLDEN_DIR / "private" / "*jago*.pdf")))
    for pf in private_files:
        res = parse_jago(pf)
        assert res.account.provider == "jago"
        assert len(res.transactions) > 0
