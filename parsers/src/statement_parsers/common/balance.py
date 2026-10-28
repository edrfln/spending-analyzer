from typing import Any


class BalanceCheckError(Exception):
    def __init__(
        self,
        page: int,
        row: int,
        prev_balance: int,
        amount: int,
        actual_balance: int,
        expected_balance: int,
    ):
        self.page = page
        self.row = row
        self.prev_balance = prev_balance
        self.amount = amount
        self.actual_balance = actual_balance
        self.expected_balance = expected_balance
        super().__init__(
            f"Balance check failed on page {page}, row {row}: "
            f"previous_balance ({prev_balance}) + amount ({amount}) = "
            f"expected {expected_balance}, but got {actual_balance}"
        )


def check_running_balance(
    rows: list[dict[str, Any]],
    initial_balance: int | None = None,
) -> None:
    """
    Validates that previous_balance + amount == current_balance for every transaction.
    Raises BalanceCheckError on the first mismatch.
    Each row dict must contain:
      - 'amount': int (minor units)
      - 'balance': int (minor units)
      - 'page': int (1-indexed)
      - 'row': int (1-indexed)
    """
    if not rows:
        return

    current_prev = initial_balance
    for i, r in enumerate(rows):
        page = r.get("page", 1)
        row_num = r.get("row", i + 1)
        amt = r["amount"]
        bal = r["balance"]

        if current_prev is not None:
            expected = current_prev + amt
            if expected != bal:
                raise BalanceCheckError(
                    page=page,
                    row=row_num,
                    prev_balance=current_prev,
                    amount=amt,
                    actual_balance=bal,
                    expected_balance=expected,
                )
        current_prev = bal
