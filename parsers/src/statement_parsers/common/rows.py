from typing import Any


def cluster_words_into_lines(words: list[dict[str, Any]], y_tolerance: float = 3.0) -> list[list[dict[str, Any]]]:
    """
    Groups words extracted via pdfplumber into visual lines based on vertical proximity (top coordinate),
    then sorts words in each line left-to-right (x0 coordinate).
    """
    if not words:
        return []

    sorted_words = sorted(words, key=lambda w: (w["top"], w["x0"]))
    lines: list[list[dict[str, Any]]] = []
    current_line: list[dict[str, Any]] = []
    current_y: float | None = None

    for w in sorted_words:
        top = float(w["top"])
        if current_y is None:
            current_y = top
            current_line.append(w)
        elif abs(top - current_y) <= y_tolerance:
            current_line.append(w)
        else:
            current_line.sort(key=lambda item: item["x0"])
            lines.append(current_line)
            current_line = [w]
            current_y = top

    if current_line:
        current_line.sort(key=lambda item: item["x0"])
        lines.append(current_line)

    return lines


def match_column(x0: float, x1: float, column_specs: dict[str, tuple[float, float]]) -> str | None:
    """
    Finds which column a word belongs to given horizontal column ranges (x_min, x_max).
    Checks midpoint of the word.
    """
    mid_x = (x0 + x1) / 2.0
    for col_name, (x_min, x_max) in column_specs.items():
        if x_min <= mid_x <= x_max:
            return col_name
    return None
