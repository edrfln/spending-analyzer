import pytest
from statement_parsers.common.amounts import parse_amount
from statement_parsers.common.months import parse_month
from statement_parsers.common.balance import check_running_balance, BalanceCheckError
from statement_parsers.common.rows import cluster_words_into_lines, match_column


def test_parse_amount_required_cases():
    assert parse_amount("1.242.207") == 124220700
    assert parse_amount("578.016,42") == 57801642
    assert parse_amount("-39.800") == -3980000
    assert parse_amount("+500.000,00") == 50000000


def test_parse_amount_additional_cases():
    assert parse_amount("-250004") == -25000400
    assert parse_amount("497.50") == 49750
    assert parse_amount("0") == 0
    assert parse_amount("Rp 10.000") == 1000000
    assert parse_amount("(15.000)") == -1500000
    assert parse_amount("100,5") == 10050


def test_parse_month():
    assert parse_month("Jan") == 1
    assert parse_month("Feb") == 2
    assert parse_month("Mar") == 3
    assert parse_month("Apr") == 4
    assert parse_month("Mei") == 5
    assert parse_month("Jun") == 6
    assert parse_month("Jul") == 7
    assert parse_month("Agu") == 8
    assert parse_month("Sep") == 9
    assert parse_month("Sept") == 9
    assert parse_month("Okt") == 10
    assert parse_month("Nov") == 11
    assert parse_month("Des") == 12

    with pytest.raises(ValueError):
        parse_month("invalid_month")


def test_check_running_balance_success():
    rows = [
        {"amount": 100000, "balance": 100000, "page": 1, "row": 1},
        {"amount": -30000, "balance": 70000, "page": 1, "row": 2},
        {"amount": 50000, "balance": 120000, "page": 1, "row": 3},
    ]
    # Starting from initial_balance 0
    check_running_balance(rows, initial_balance=0)
    # Starting with None, row 0 sets the baseline
    check_running_balance(rows)


def test_check_running_balance_failure():
    rows = [
        {"amount": 100000, "balance": 100000, "page": 1, "row": 1},
        {"amount": -30000, "balance": 75000, "page": 1, "row": 2},  # 100000 - 30000 != 75000
    ]
    with pytest.raises(BalanceCheckError) as exc_info:
        check_running_balance(rows, initial_balance=0)

    err = exc_info.value
    assert err.page == 1
    assert err.row == 2
    assert err.prev_balance == 100000
    assert err.amount == -30000
    assert err.actual_balance == 75000
    assert err.expected_balance == 70000


def test_check_running_balance_row1_attribution():
    rows = [
        {"amount": 50000, "balance": 100000, "page": 1, "row": 1},
        {"amount": 20000, "balance": 120000, "page": 1, "row": 2},
    ]
    with pytest.raises(BalanceCheckError) as exc_info:
        check_running_balance(rows, initial_balance=0)

    err = exc_info.value
    assert err.row == 1
    assert err.page == 1
    assert err.prev_balance == 0
    assert err.amount == 50000
    assert err.expected_balance == 50000
    assert err.actual_balance == 100000


def test_cluster_words_and_match_column():
    words = [
        {"text": "01", "top": 10.0, "x0": 20.0, "x1": 30.0},
        {"text": "Okt", "top": 10.5, "x0": 35.0, "x1": 50.0},
        {"text": "50.000", "top": 10.2, "x0": 300.0, "x1": 350.0},
        {"text": "Next", "top": 25.0, "x0": 20.0, "x1": 40.0},
    ]
    lines = cluster_words_into_lines(words, y_tolerance=2.0)
    assert len(lines) == 2
    assert len(lines[0]) == 3
    assert len(lines[1]) == 1

    cols = {"date": (10.0, 100.0), "amount": (250.0, 400.0)}
    assert match_column(20.0, 30.0, cols) == "date"
    assert match_column(300.0, 350.0, cols) == "amount"
    assert match_column(500.0, 550.0, cols) is None
