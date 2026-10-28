import re


def parse_amount(val: str | int | float) -> int:
    """
    Parses currency strings into integer minor units (cents).
    Examples:
      "1.242.207" -> 124220700
      "578.016,42" -> 57801642
      "-39.800" -> -3980000
      "+500.000,00" -> 50000000
      "-250004" -> -25000400
      "497.50" -> 49750
    """
    if isinstance(val, int):
        return val * 100
    if isinstance(val, float):
        return round(val * 100)

    s = val.strip()
    if not s:
        return 0

    # Handle parenthesis negative e.g. (50.000)
    is_negative = False
    if s.startswith("(") and s.endswith(")"):
        is_negative = True
        s = s[1:-1].strip()
    elif s.startswith("-"):
        is_negative = True
        s = s[1:].strip()
    elif s.startswith("+"):
        s = s[1:].strip()

    # Remove currency prefixes like "Rp", "IDR", spaces
    s = re.sub(r"(?i)^(rp|idr)\.?\s*", "", s).strip()

    # If comma is present, comma is the decimal separator
    if "," in s:
        parts = s.split(",")
        integer_str = parts[0].replace(".", "").replace(" ", "")
        decimal_str = parts[1].strip() if len(parts) > 1 else "00"
        dec_cents = int((decimal_str + "00")[:2])
        int_units = int(integer_str) if integer_str and integer_str != "-" else 0
        total = abs(int_units) * 100 + dec_cents
    else:
        # No comma. Check dots.
        dots = s.count(".")
        if dots == 0:
            int_units = int(s) if s else 0
            total = abs(int_units) * 100
        elif dots == 1:
            int_part, frac_part = s.split(".")
            # If 3 digits after the dot, treat as thousands separator (e.g. 39.800)
            if len(frac_part) == 3:
                int_units = int(int_part + frac_part)
                total = abs(int_units) * 100
            elif len(frac_part) in (1, 2):
                # Standard decimal (e.g. 497.50)
                int_units = int(int_part) if int_part else 0
                dec_cents = int((frac_part + "00")[:2])
                total = abs(int_units) * 100 + dec_cents
            else:
                int_units = int(int_part + frac_part)
                total = abs(int_units) * 100
        else:
            # Multiple dots e.g. 1.242.207 -> all thousands separators
            clean = s.replace(".", "").replace(" ", "")
            int_units = int(clean) if clean else 0
            total = abs(int_units) * 100

    return -total if is_negative else total
