import json
from pathlib import Path
import subprocess
import sys
import pytest

GOLDEN_DIR = Path(__file__).parent / "golden"


def test_cli_jago():
    pdf_path = GOLDEN_DIR / "jago_sample.pdf"
    cmd = [sys.executable, "-m", "statement_parsers.cli", "--bank", "auto", str(pdf_path)]
    proc = subprocess.run(cmd, capture_output=True, text=True)

    assert proc.returncode == 0, f"CLI stderr: {proc.stderr}"
    data = json.loads(proc.stdout)
    assert data["account"]["provider"] == "jago"
    assert len(data["transactions"]) == 4


def test_cli_seabank():
    pdf_path = GOLDEN_DIR / "seabank_sample.pdf"
    cmd = [sys.executable, "-m", "statement_parsers.cli", "--bank", "auto", str(pdf_path)]
    proc = subprocess.run(cmd, capture_output=True, text=True)

    assert proc.returncode == 0, f"CLI stderr: {proc.stderr}"
    data = json.loads(proc.stdout)
    assert data["account"]["provider"] == "seabank"
    assert len(data["transactions"]) == 4


def test_cli_balance_failure_exit_code_2(monkeypatch, tmp_path):
    # Test that a balance check error outputs to stderr and exits with 2
    from statement_parsers.common.balance import BalanceCheckError
    from statement_parsers import cli

    def mock_parse_jago(_):
        raise BalanceCheckError(
            page=1,
            row=5,
            prev_balance=100000,
            amount=-20000,
            actual_balance=70000,
            expected_balance=80000,
        )

    monkeypatch.setattr(cli, "parse_jago", mock_parse_jago)
    monkeypatch.setattr(cli, "detect_bank", lambda _: "jago")
    monkeypatch.setattr(sys, "argv", ["statement-parse", "--bank", "jago", "dummy.pdf"])

    with pytest.raises(SystemExit) as exc:
        cli.main()

    assert exc.value.code == 2
