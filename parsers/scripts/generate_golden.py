import csv
import os
from pathlib import Path
from reportlab.lib.pagesizes import letter
from reportlab.pdfgen import canvas

PROJECT_ROOT = Path(__file__).resolve().parents[2]


def generate_jago_pdf(path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    c = canvas.Canvas(str(path), pagesize=letter)

    # Header text
    c.setFont("Helvetica-Bold", 14)
    c.drawString(30, 750, "Bank Jago")
    c.setFont("Helvetica", 10)
    c.drawString(30, 730, "No. Kantong : 100234567890")
    c.drawString(30, 715, "Nama Kantong : Kantong Utama")
    c.drawString(30, 700, "Saldo Awal : 0,00")

    # Table Header at y = 670
    c.setFont("Helvetica-Bold", 9)
    c.drawString(30, 670, "Tanggal & Waktu")
    c.drawString(120, 670, "Sumber/Tujuan")
    c.drawString(220, 670, "Rincian Transaksi")
    c.drawString(360, 670, "Catatan")
    c.drawString(440, 670, "Jumlah")
    c.drawString(510, 670, "Saldo")

    c.setFont("Helvetica", 9)

    # Row 1
    # Line 1:
    c.drawString(30, 640, "01 Okt 2026")
    c.drawString(120, 640, "BCA Digital")
    c.drawString(220, 640, "Transfer Masuk")
    c.drawString(440, 640, "+1.000.000,00")
    c.drawString(510, 640, "1.000.000,00")
    # Line 2 (wrapped):
    c.drawString(30, 626, "10.15")
    c.drawString(120, 626, "001122334455")

    # Row 2
    # Line 1:
    c.drawString(30, 595, "02 Okt 2026")
    c.drawString(120, 595, "GoPay")
    c.drawString(220, 595, "Pay - GO-FOOD Nuju Coffee")
    c.drawString(440, 595, "-39.800")
    c.drawString(510, 595, "960.200,00")
    # Line 2 (wrapped):
    c.drawString(30, 581, "12.30")
    c.drawString(220, 581, "(Kopi), Pringsewu #F-29471")

    # Row 3
    # Line 1:
    c.drawString(30, 550, "03 Okt 2026")
    c.drawString(120, 550, "ShopeePay")
    c.drawString(220, 550, "Pay - Domino&#39;s Pizza")
    c.drawString(360, 550, "Lunch")
    c.drawString(440, 550, "-125.000")
    c.drawString(510, 550, "835.200,00")
    # Line 2 (wrapped):
    c.drawString(30, 536, "15.45")
    c.drawString(220, 536, "#F-88231")

    # Row 4
    # Line 1:
    c.drawString(30, 505, "05 Okt 2026")
    c.drawString(120, 505, "PT Bank Jago Tbk")
    c.drawString(220, 505, "Bunga Kantong")
    c.drawString(440, 505, "+1.200,50")
    c.drawString(510, 505, "836.400,50")
    # Line 2 (wrapped):
    c.drawString(30, 491, "09.00")

    c.save()


def generate_seabank_pdf(path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    c = canvas.Canvas(str(path), pagesize=letter)

    # Header
    c.setFont("Helvetica-Bold", 14)
    c.drawString(30, 750, "PT BANK SEABANK INDONESIA")
    c.setFont("Helvetica-Bold", 11)
    c.drawString(30, 735, "REKENING KORAN")
    c.setFont("Helvetica", 9)
    c.drawString(30, 720, "Periode: 01 SEP 2026 sampai 30 SEP 2026")
    c.drawString(30, 705, "No. Rekening : 9012345678")
    c.drawString(30, 690, "Nama Pemilik : JANE DOE")

    # Summary
    c.drawString(320, 735, "Saldo Awal : 5.000.000,00")
    c.drawString(320, 720, "Transaksi Keluar : 3.050.000,00")
    c.drawString(320, 705, "Transaksi Masuk : 2.500.000,00")
    c.drawString(320, 690, "Saldo Akhir : 4.450.000,00")

    # Table Header
    c.setFont("Helvetica-Bold", 9)
    c.drawString(30, 660, "Tanggal")
    c.drawString(90, 660, "Rincian Transaksi")
    c.drawString(300, 660, "Keluar")
    c.drawString(400, 660, "Masuk")
    c.drawString(500, 660, "Saldo Akhir")

    c.setFont("Helvetica", 9)

    # Row 1
    # Line 1:
    c.drawString(30, 630, "01 SEP")
    c.drawString(90, 630, "Transfer Masuk")
    c.drawString(400, 630, "2.000.000,00")
    c.drawString(500, 630, "7.000.000,00")
    # Line 2 (wrapped detail):
    c.drawString(90, 616, "BCA Digital 001122334455")

    # Row 2
    # Line 1:
    c.drawString(30, 585, "05 SEP")
    c.drawString(90, 585, "Pembayaran Tagihan SpayLater")
    c.drawString(300, 585, "1.500.000,00")
    c.drawString(500, 585, "5.500.000,00")

    # Row 3
    # Line 1:
    c.drawString(30, 540, "10 SEP")
    c.drawString(90, 540, "Indodana Multifinance")
    c.drawString(300, 540, "1.550.000,00")
    c.drawString(500, 540, "3.950.000,00")

    # Row 4
    # Line 1:
    c.drawString(30, 495, "30 SEP")
    c.drawString(90, 495, "Bunga Tabungan Bulanan")
    c.drawString(400, 495, "500.000,00")
    c.drawString(500, 495, "4.450.000,00")

    c.save()


def generate_blu_sept_csv(path: Path) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)

    opening_balance = 10000000.00
    total_income_target = 14508380.50
    total_expense_target = 14916412.50

    rows: list[list[str]] = [
        ["Rekening / Account", ":", "bluAccount - 001122334455", "", ""],
        ["Nama / Name", ":", "JANE DOE", "", ""],
        ["Mata Uang / Currency", ":", "IDR (Rp)", "", ""],
        ["", "", "", "", ""],
        ["Tanggal / Date", "Keterangan / Remarks", "Nominal / Amount", "Tipe / Type", "Sisa Saldo / Remaining Balance"]
    ]

    incomes = [
        ("01/09/2026", "Transfer Masuk | PT EXAMPLE EMPLOYER | SALARY-0926", 14000000.00),
        ("05/09/2026", "Cashback | BLUKKMAPP26AP", 25000.00),
        ("15/09/2026", "Transfer Masuk | PT TIKET COM | REIMBURSE-SEP", 450000.00),
        ("20/09/2026", "Cashback | QRISPROMO26", 15000.00),
        ("25/09/2026", "Transfer Masuk | PAYEE B | REF-2947192", 18000.00),
        ("30/09/2026", "Bunga | BCA Digital", 380.50),
    ]

    self_transfers = [
        ("01/09/2026", "Transfer ke JANE DOE | SEABANK | 1788247493001419", 2000000.00),
        ("02/09/2026", "Transfer ke JANE DOE | JAGO | 1788247493001420", 2700000.00),
        ("03/09/2026", "Transfer ke bluSaving | 001122334455 | 1788247493001421", 3000000.00),
    ]

    regular_expenses = []
    regular_expenses.append(("04/09/2026", "Pembelian Token PLN | PLN 1234567890 | 17775903661850094200", 200000.00))
    regular_expenses.append(("04/09/2026", "Biaya Admin PLN | PLN 1234567890 | 17775903661850094200", 2500.00))
    regular_expenses.append(("05/09/2026", "Top Up E-Wallet | GOPAY 08123456789 | 17775903661850094210", 250000.00))
    regular_expenses.append(("05/09/2026", "Biaya Top Up E-Wallet | GOPAY 08123456789 | 17775903661850094210", 1000.00))
    regular_expenses.append(("06/09/2026", "Klik Indomaret | BLU260906133333132035", 115000.00))
    regular_expenses.append(("07/09/2026", "Pembayaran QRIS | ASTRO INDONESIA | 9e5d8b5e5dt4mo755771", 185000.00))
    regular_expenses.append(("08/09/2026", "Pembayaran QRIS | Shopee Indonesia 21573212 | 4UR58PIZIG3ox7e14014", 260000.00))
    regular_expenses.append(("30/09/2026", "Pajak Bunga | BCA Digital", 76.10))

    allocated_so_far = sum(amt for _, _, amt in self_transfers) + sum(amt for _, _, amt in regular_expenses)
    remaining_expense = total_expense_target - allocated_so_far
    remaining_count = 65

    base_amt = int((remaining_expense - 0.40) / remaining_count)
    diff = remaining_expense - (base_amt * remaining_count)

    categories_cycle = [
        "Pembayaran QRIS | HUMBLE BAKER JAKARTA | REF-HB",
        "Pembayaran QRIS | A&W RESTAURANT | REF-AW",
        "Pembayaran QRIS | DAMRI BANDARA | REF-DM",
        "Pembayaran QRIS | GoRide PT GOJEK | REF-GR",
        "Pembelian Paket Data | INDOSAT 085664640935 | REF-IS",
        "Pembayaran QRIS | TIX ID CINEMA | REF-TX",
        "Pembayaran QRIS | HoYoverse | REF-HY",
        "Pembayaran QRIS | Kimi Petshop | REF-KP",
        "Transfer ke PAYEE A | BCA | REF-BS",
    ]

    for i in range(remaining_count):
        day = 1 + (i % 28)
        date_str = f"{day:02d}/09/2026"
        desc = f"{categories_cycle[i % len(categories_cycle)]}{i:03d}"
        amt = float(base_amt)
        if i == 0:
            amt += round(diff, 2)
        regular_expenses.append((date_str, desc, amt))

    all_expenses = self_transfers + regular_expenses

    all_txns = []
    for d, desc, amt in incomes:
        all_txns.append((d, desc, amt, "Pemasukan"))
    for d, desc, amt in all_expenses:
        all_txns.append((d, desc, -amt, "Pengeluaran"))

    all_txns.sort(key=lambda t: int(t[0].split("/")[0]))

    current_balance = opening_balance
    for d, desc, amt, txn_type in all_txns:
        current_balance += amt
        amt_str = f"{amt:.2f}".rstrip("0").rstrip(".") if "." in f"{amt:.2f}" else f"{amt:.0f}"
        if amt > 0:
            amt_str = f"{amt:.2f}".rstrip("0").rstrip(".")
        bal_str = f"{current_balance:.2f}".rstrip("0").rstrip(".")
        rows.append([d, desc, amt_str, txn_type, bal_str])

    rows.append(["", "", "", "", ""])
    rows.append(["Saldo Awal / Initial Balance", ":", f"{opening_balance:.2f}".rstrip("0").rstrip("."), "", ""])
    rows.append(["Total Pemasukan / Total Income", ":", f"{total_income_target:.2f}".rstrip("0").rstrip("."), "", ""])
    rows.append(["Total Pengeluaran / Total Expense", ":", f"{total_expense_target:.2f}".rstrip("0").rstrip("."), "", ""])
    rows.append(["Saldo Akhir / Ending Balance", ":", f"{current_balance:.2f}".rstrip("0").rstrip("."), "", ""])
    rows.append(['""', "", "", "", ""])
    rows.append(['""', "", "", "", ""])

    with open(path, "w", encoding="utf-8-sig", newline="") as f:
        writer = csv.writer(f)
        writer.writerows(rows)


def main():
    generate_jago_pdf(PROJECT_ROOT / "parsers/tests/golden/jago_sample.pdf")
    generate_seabank_pdf(PROJECT_ROOT / "parsers/tests/golden/seabank_sample.pdf")
    generate_blu_sept_csv(PROJECT_ROOT / "testdata/blu_sept_2026.csv")
    print("Regenerated golden test files successfully!")


if __name__ == "__main__":
    main()
