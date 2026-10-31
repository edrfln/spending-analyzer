from typing import Literal, Optional
from pydantic import BaseModel, ConfigDict


class AccountInfo(BaseModel):
    model_config = ConfigDict(extra="forbid")

    provider: Literal["blu", "jago", "seabank", "gopay", "saqu"]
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
