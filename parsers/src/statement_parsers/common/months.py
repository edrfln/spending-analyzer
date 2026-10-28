import re
from datetime import datetime, timezone, timedelta

WIB = timezone(timedelta(hours=7))

INDONESIAN_MONTHS = {
    "jan": 1, "januari": 1, "january": 1,
    "feb": 2, "februari": 2, "february": 2,
    "mar": 3, "maret": 3, "march": 3,
    "apr": 4, "april": 4,
    "mei": 5, "may": 5,
    "jun": 6, "juni": 6, "june": 6,
    "jul": 7, "juli": 7, "july": 7,
    "agu": 8, "ags": 8, "agt": 8, "agustus": 8, "aug": 8, "august": 8,
    "sep": 9, "sept": 9, "september": 9,
    "okt": 10, "oktober": 10, "oct": 10, "october": 10,
    "nov": 11, "nop": 11, "november": 11,
    "des": 12, "desember": 12, "dec": 12, "december": 12,
}


def parse_month(month_str: str) -> int:
    """Parses an Indonesian or English month string into a month number (1-12)."""
    key = month_str.strip().lower()
    if key in INDONESIAN_MONTHS:
        return INDONESIAN_MONTHS[key]
    raise ValueError(f"Unknown month string: {month_str}")


def format_wib(dt: datetime) -> str:
    """Formats a datetime as RFC 3339 with +07:00 timezone."""
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=WIB)
    else:
        dt = dt.astimezone(WIB)
    return dt.isoformat()
