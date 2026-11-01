from typing import Literal, Optional
from pydantic import BaseModel, ConfigDict


class AccountInfo(BaseModel):
    model_config = ConfigDict(extra="forbid")

    provider: Literal["blu", "jago", "seabank", "gopay", "saqu", "bca"]
    account_no: Optional[str] = None
    account_name: Optional[str] = None


class Transaction(BaseModel):
    model_config = ConfigDict(extra="forbid")

    posted_at: str
    amount: int
    balance: int
    description: str
    counterparty_name: Optional[str] = None
    counterparty_bank: Optional[str] = None
    counterparty_account: Optional[str] = None
    ref: Optional[str] = None
    type: Optional[str] = None


class PaymentHint(BaseModel):
    """A GoPay payment funded by a bank account: what it was for, to label that bank's row."""

    model_config = ConfigDict(extra="forbid")

    posted_at: str
    amount: int
    merchant: str
    ref: Optional[str] = None


class StatementOutput(BaseModel):
    model_config = ConfigDict(extra="forbid")

    account: AccountInfo
    period_start: str
    period_end: str
    opening_balance: int
    closing_balance: int
    transactions: list[Transaction]
    # Rows in the statement left out on purpose (e.g. paid from another account's own statement).
    excluded_rows: int = 0
    # GoPay payments funded by a bank account; the bank's statement shows the money leaving
    # but not what it bought, so these name the merchant.
    payment_hints: list[PaymentHint] = []
