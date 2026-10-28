from statement_parsers.models import AccountInfo, StatementOutput


def parse_gopay(file_path: str) -> StatementOutput:
    """
    Stub parser for GoPay statements.
    To be fully implemented once a sample statement is provided.
    """
    raise NotImplementedError(
        "GoPay statement format is not finalized yet. "
        "Please provide a sample statement file to complete this parser."
    )
