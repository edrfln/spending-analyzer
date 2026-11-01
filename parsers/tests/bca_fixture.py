"""Fake BCA "Laporan Mutasi Rekening" e-statement laid out like the real one (fake names and numbers)."""
from pathlib import Path

from reportlab.lib.pagesizes import A4
from reportlab.pdfgen import canvas

# (date, kind lines, detail lines, amount as printed, debit, balance as printed or "")
# Same-day rows print the balance on the last row of the day only.
PAGE_1 = [
    ("02/12", ["BI-FAST CR"], ["BIF TRANSFER DR", "542", "JANE DOE"], "2,000,000.00", False, ""),
    ("02/12", ["TRSF E-BANKING DB", "TANGGAL :01/12"], ["0112/FTFVA/WS95001", "12345/CONTOH PAYEE", "-", "-", "8800123456"],
     "150,000.00", True, "3,350,000.00"),
    ("15/12", ["BIAYA ADM"], [], "10,000.00", True, "3,340,000.00"),
]
PAGE_2 = [
    ("31/12", ["BUNGA"], [], "1,234.56", False, "3,341,234.56"),
    ("PEND", ["TARIKAN ATM", "TANGGAL :31/12"], ["CONTOH ATM"], "100,000.00", True, "3,241,234.56"),
]
SUMMARY = [
    ("SALDO AWAL", "1,500,000.00", ""),
    ("MUTASI CR", "2,001,234.56", "2"),
    ("MUTASI DB", "260,000.00", "3"),
    ("SALDO AKHIR", "3,241,234.56", ""),
]


def write_bca_pdf(path: Path, pages=(PAGE_1, PAGE_2), summary=SUMMARY, opening: str = "1,500,000.00") -> None:
    c = canvas.Canvas(str(path), pagesize=A4)
    height = A4[1]

    for page_no, rows in enumerate(pages, start=1):
        y = height - 30
        c.setFont("Helvetica", 8)

        def text(x: float, s: str) -> None:
            c.drawString(x, y, s)

        text(170, "REKENING TAHAPAN")
        y -= 14
        text(25, "KCP CONTOH")
        y -= 12
        text(25, "JANE DOE")
        text(270, "NO. REKENING : 1234567890")
        y -= 12
        text(270, f"HALAMAN : {page_no} /{len(pages)}")
        y -= 12
        text(270, "PERIODE : DESEMBER 2026")
        y -= 12
        text(270, "MATA UANG : IDR")
        y -= 30
        text(33, "TANGGAL")
        text(164, "KETERANGAN")
        text(308, "CBG")
        text(380, "MUTASI")
        text(501, "SALDO")
        y -= 18

        if page_no == 1:
            text(44, "01/12")
            text(89, "SALDO AWAL")
            c.drawRightString(569, y, opening)
            y -= 14

        for date, kinds, details, amount, debit, balance in rows:
            text(44, date)
            c.drawRightString(437, y, amount)
            if debit:
                text(442, "DB")
            if balance:
                c.drawRightString(569, y, balance)
            for i in range(max(len(kinds), len(details), 1)):
                if i < len(kinds):
                    text(89, kinds[i])
                if i < len(details):
                    text(194, details[i])
                y -= 12
            y -= 2

        if page_no == len(pages):
            y -= 30
            for label, value, count in summary:
                text(208, label)
                text(265, ":")
                c.drawRightString(368, y, value)
                if count:
                    c.drawRightString(417, y, count)
                y -= 12
        else:
            y -= 20
            text(208, "Bersambung ke Halaman berikut")
        c.showPage()

    c.save()
