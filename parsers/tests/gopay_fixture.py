"""Fake GoPay "Transaction History" e-statement laid out like the real one (fake names, numbers, ids)."""
from pathlib import Path

from reportlab.lib.pagesizes import A4
from reportlab.pdfgen import canvas

# (date, time, description lines, id parts, payment method lines, amount as printed)
ROWS = [
    ("29/09/2026", "14:55", ["GoTagihan"], ["0420260929AAAA1111", "x1ID"], ["Jago"], "-Rp50.000"),
    ("28/09/2026", "10:03", ["Toko Contoh"], ["0220260928BBBB2222", "y2ID"], ["Tabungan by Jago"], "-Rp11.500"),
    ("22/09/2026", "16:26", ["Warung Contoh, Jalan Contoh,", "Kota Contoh"], ["0220260922CCCC3333", "z3ID"],
     ["GoPay Coins", "GoPay Later"], "-Rp48.400"),
    ("22/09/2026", "15:44", ["Hadiah kartu gosok"], ["0420260922DDDD4444", "w4ID"], ["GoPay Coins"], "22"),
    ("20/09/2026", "14:14", ["Diterima dari Budi Contoh"], ["0220260920EEEE5555", "v5ID"], ["Tabungan by Jago"], "Rp8.000"),
    ("09/09/2026", "12:28", ["Kedai Contoh"], ["0520260909FFFF6666", "u6ID"], ["GoPay Later"], "-Rp35.100"),
]
TOTALS = "22 100 Rp8.000 Rp144.900"  # coins earned, coins used, income, spending (net of coins used)


def write_gopay_pdf(path: Path, rows=ROWS, totals: str = TOTALS) -> None:
    c = canvas.Canvas(str(path), pagesize=A4)
    height = A4[1]
    y = height - 30
    c.setFont("Helvetica", 8)

    def text(x: float, s: str) -> None:
        c.drawString(x, y, s)

    text(21, "E-statement Halaman 1 dari 1 Periode transaksi : 1 September 2026 - 30 September 2026")
    y -= 40
    text(21, "Jane Doe")
    y -= 12
    text(21, "Total Coins didapatkan Total Coins dipakai Total pemasukan Total pengeluaran")
    y -= 12
    text(21, "+6281200000001")
    y -= 12
    text(21, totals)
    y -= 12
    text(21, "jane.doe@example.com")
    y -= 40

    text(21, "Tanggal")
    text(95, "Transaksi")
    text(267, "ID transaksi")
    text(381, "Metode")
    text(411, "pembayaran")
    text(507, "Jumlah")
    y -= 22

    for date, time, desc, id_parts, methods, amount in rows:
        text(21, date)
        c.drawString(95, y, desc[0])
        c.drawString(267, y, id_parts[0])
        c.drawString(396, y, methods[0])
        c.drawRightString(574, y, amount)
        y -= 11
        text(21, time)
        for i in range(1, max(len(desc), 2)):
            if i < len(desc):
                c.drawString(95, y, desc[i])
            if i == 1:
                c.drawString(267, y, id_parts[1])
            if i < len(methods):
                c.drawString(396, y, methods[i])
            y -= 11
        # A longer method list wraps further down, below the time line.
        for extra in methods[max(len(desc), 2):]:
            c.drawString(396, y, extra)
            y -= 11
        y -= 12
    c.save()
