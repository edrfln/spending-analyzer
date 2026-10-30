package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/edrfln/spending-analyzer/internal/config"
	"github.com/edrfln/spending-analyzer/internal/enrich"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/store"
)

func main() {
	exitCode := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr)
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		printUsage(stderr)
		return 1
	}

	command := args[0]
	switch command {
	case "import":
		return handleImport(ctx, args[1:], stdout, stderr)
	case "accounts":
		return handleAccounts(ctx, args[1:], stdout, stderr)
	case "delete":
		return handleDelete(ctx, args[1:], stdout, stderr)
	case "recompute":
		return handleRecompute(ctx, args[1:], stdout, stderr)
	case "help", "--help", "-h":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n\n", command)
		printUsage(stderr)
		return 1
	}
}

func handleImport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		accountFlag    = fs.String("account", "", "account ID or slug (e.g. 1 or 'blu')")
		dbFlag         = fs.String("db", "", "path to SQLite database (default: config or data/spending.db)")
		uploadsDirFlag = fs.String("uploads-dir", "", "directory for statement file storage (default: uploads next to the database)")
		parsersDirFlag = fs.String("parsers-dir", "parsers", "directory containing statement parsers")
	)

	if err := fs.Parse(args); err != nil {
		return 1
	}

	remaining := fs.Args()
	if len(remaining) < 1 {
		fmt.Fprintf(stderr, "Error: missing statement file argument\n\nUsage: spend import [flags] <file>\n")
		return 1
	}
	filePath := remaining[0]

	// 1. Resolve database path
	cfg, _ := config.Load()
	dbPath := *dbFlag
	if dbPath == "" {
		if cfg != nil && cfg.DBPath != "" {
			dbPath = cfg.DBPath
		} else {
			dbPath = "data/spending.db"
		}
	}

	// 2. Open store (applies WAL mode and runs embedded goose migrations)
	st, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "Error: opening database %q: %v\n", dbPath, err)
		return 1
	}
	defer func() { _ = st.Close() }()

	// 3. Resolve optional account flag (can be ID or slug)
	var resolvedAccountID int64
	accountVal := strings.TrimSpace(*accountFlag)
	if accountVal != "" {
		if id, err := strconv.ParseInt(accountVal, 10, 64); err == nil && id > 0 {
			acct, err := st.Queries().GetAccountByID(ctx, id)
			if err != nil {
				fmt.Fprintf(stderr, "Error: account ID %d not found: %v\n", id, err)
				return 1
			}
			resolvedAccountID = acct.ID
		} else {
			acct, err := st.Queries().GetAccountByProvider(ctx, strings.ToLower(accountVal))
			if err != nil {
				fmt.Fprintf(stderr, "Error: account provider %q not found: %v\n", accountVal, err)
				return 1
			}
			resolvedAccountID = acct.ID
		}
	}

	// 4. Initialize Ingest Service
	uploadsDir := *uploadsDirFlag
	if uploadsDir == "" {
		uploadsDir = filepath.Join(filepath.Dir(dbPath), "uploads")
	}
	ingestSvc := ingest.NewService(st,
		ingest.WithUploadsDir(uploadsDir),
		ingest.WithParsersDir(*parsersDirFlag),
	)

	// 5. Ingest statement
	result, err := ingestSvc.ImportPath(ctx, resolvedAccountID, filePath)
	if err != nil {
		if balErr, ok := ingest.AsBalanceError(err); ok {
			fmt.Fprintf(stderr, "Error: statement rejected due to balance mismatch\n")
			fmt.Fprintf(stderr, "  Page:             %d\n", balErr.Page)
			fmt.Fprintf(stderr, "  Row:              %d\n", balErr.Row)
			fmt.Fprintf(stderr, "  Previous Balance: %s (%d cents)\n", formatRupiah(balErr.PreviousBalance), balErr.PreviousBalance)
			fmt.Fprintf(stderr, "  Amount:           %s (%d cents)\n", formatRupiah(balErr.Amount), balErr.Amount)
			fmt.Fprintf(stderr, "  Expected Balance: %s (%d cents)\n", formatRupiah(balErr.ExpectedBalance), balErr.ExpectedBalance)
			fmt.Fprintf(stderr, "  Actual Balance:   %s (%d cents)\n", formatRupiah(balErr.ActualBalance), balErr.ActualBalance)
			return 1
		}
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}

	// 6. Print summary
	var dateRange string
	if !result.PeriodStart.IsZero() && !result.PeriodEnd.IsZero() {
		dateRange = fmt.Sprintf("%s to %s", result.PeriodStart.Format("2006-01-02"), result.PeriodEnd.Format("2006-01-02"))
	} else if !result.PeriodStart.IsZero() {
		dateRange = fmt.Sprintf("From %s", result.PeriodStart.Format("2006-01-02"))
	} else {
		dateRange = "N/A"
	}

	accountDisplay := result.AccountName
	if result.Provider != "" {
		accountDisplay = fmt.Sprintf("%s (provider: %s, ID: %d)", result.AccountName, result.Provider, result.AccountID)
	}

	fmt.Fprintf(stdout, "Statement imported successfully:\n")
	fmt.Fprintf(stdout, "  Account:         %s\n", accountDisplay)
	fmt.Fprintf(stdout, "  Date Range:      %s\n", dateRange)
	fmt.Fprintf(stdout, "  Opening Balance: %s (%d cents)\n", formatRupiah(result.OpeningBalance), result.OpeningBalance)
	fmt.Fprintf(stdout, "  Closing Balance: %s (%d cents)\n", formatRupiah(result.ClosingBalance), result.ClosingBalance)
	fmt.Fprintf(stdout, "  Total Rows:      %d (Added: %d, Skipped: %d)\n", result.TotalRows, result.AddedRows, result.SkippedRows)
	fmt.Fprintf(stdout, "  File Hash:       %s\n", result.FileHash)

	// Trigger automatic enrichment pipeline recompute
	var ownerNames []string
	if cfg != nil {
		ownerNames = cfg.OwnerNames
	}
	pipeline := enrich.NewPipeline(st, nil, ownerNames)
	if err := pipeline.RecomputeAll(ctx); err != nil {
		fmt.Fprintf(stderr, "Warning: failed to recompute enrichment: %v\n", err)
	}

	return 0
}

func handleAccounts(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("accounts", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbFlag := fs.String("db", "", "path to SQLite database (default: config or data/spending.db)")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	dbPath := *dbFlag
	if dbPath == "" {
		if cfg, err := config.Load(); err == nil && cfg.DBPath != "" {
			dbPath = cfg.DBPath
		} else {
			dbPath = "data/spending.db"
		}
	}

	st, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "Error: opening database %q: %v\n", dbPath, err)
		return 1
	}
	defer func() { _ = st.Close() }()

	accounts, err := st.Queries().ListAccountsWithLastImport(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "Error: listing accounts: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "%-4s %-12s %-24s %-8s %-7s %-7s %-20s %-12s\n",
		"ID", "PROVIDER", "NAME", "KIND", "IS_OWN", "TRACKED", "LAST_IMPORTED_AT", "IMPORTED_UPTO")
	fmt.Fprintf(stdout, "%s\n", strings.Repeat("-", 100))
	for _, a := range accounts {
		isOwn := "false"
		if a.IsOwn == 1 {
			isOwn = "true"
		}
		tracked := "false"
		if a.Tracked == 1 {
			tracked = "true"
		}
		lastImport := "-"
		if a.LastImportedAt != nil {
			if s, ok := a.LastImportedAt.(string); ok && s != "" {
				lastImport = s
			}
		}
		importedUpto := "-"
		if a.ImportedUpto != nil {
			if s, ok := a.ImportedUpto.(string); ok && s != "" {
				importedUpto = s
			}
		}
		fmt.Fprintf(stdout, "%-4d %-12s %-24s %-8s %-7s %-7s %-20s %-12s\n",
			a.ID, a.Provider, a.Name, a.Kind, isOwn, tracked, lastImport, importedUpto)
	}
	return 0
}

func printUsage(out io.Writer) {
	fmt.Fprintln(out, `spend - personal spending analyzer CLI

Usage:
  spend <command> [flags] [arguments]

Commands:
  import [flags] <file>  Import and parse a statement file
  accounts [flags]       List tracked and untracked accounts
  delete [flags]         Delete imported statements and transactions
  recompute              Recompute enrichment and categorization
  help                   Show this help message

Flags for 'import':
  --account string       Account ID or provider slug (e.g. 1, 'blu', 'jago')
  --db string            Path to SQLite database (default: config or data/spending.db)
  --uploads-dir string   Directory for raw statement storage (default: uploads next to the database)
  --parsers-dir string   Directory containing statement parsers (default: parsers)

Flags for 'delete':
  --import int           Import ID to delete
  --all                  Delete all imported statements and transactions
  --db string            Path to SQLite database (default: config or data/spending.db)

Flags for 'accounts':
  --db string            Path to SQLite database (default: config or data/spending.db)`)
}

func handleDelete(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("delete", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		importIDFlag = fs.Int64("import", 0, "import ID to delete")
		allFlag      = fs.Bool("all", false, "delete all imported statements and transactions")
		dbFlag       = fs.String("db", "", "path to SQLite database (default: config or data/spending.db)")
	)

	if err := fs.Parse(args); err != nil {
		return 1
	}

	if *importIDFlag <= 0 && !*allFlag {
		fmt.Fprintf(stderr, "Error: specify either --import <id> or --all\n\nUsage: spend delete [flags]\n")
		return 1
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "Error: loading config: %v\n", err)
		return 1
	}

	dbPath := *dbFlag
	if dbPath == "" {
		if cfg.DBPath != "" {
			dbPath = cfg.DBPath
		} else {
			dbPath = "data/spending.db"
		}
	}

	st, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "Error: opening database %q: %v\n", dbPath, err)
		return 1
	}
	defer st.Close()

	pipeline := enrich.NewPipeline(st, nil, cfg.OwnerNames)

	if *allFlag {
		impCount, txCount, err := st.DeleteAllImports(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "Error: deleting all imports: %v\n", err)
			return 1
		}
		if err := pipeline.RecomputeAll(ctx); err != nil {
			fmt.Fprintf(stderr, "Error: imports deleted but recompute failed: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Successfully deleted all %d imports (%d transactions removed).\n", impCount, txCount)
		return 0
	}

	importID := *importIDFlag
	if _, err := st.Queries().GetImportByID(ctx, importID); err != nil {
		fmt.Fprintf(stderr, "Error: import %d not found: %v\n", importID, err)
		return 1
	}

	txCount, err := st.DeleteImport(ctx, importID)
	if err != nil {
		fmt.Fprintf(stderr, "Error: deleting import %d: %v\n", importID, err)
		return 1
	}
	if err := pipeline.RecomputeAll(ctx); err != nil {
		fmt.Fprintf(stderr, "Error: import deleted but recompute failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Successfully deleted import %d (%d transactions removed).\n", importID, txCount)
	return 0
}

func handleRecompute(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("recompute", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dbFlag := fs.String("db", "", "path to SQLite database (default: config or data/spending.db)")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "Error: loading config: %v\n", err)
		return 1
	}

	dbPath := *dbFlag
	if dbPath == "" {
		if cfg.DBPath != "" {
			dbPath = cfg.DBPath
		} else {
			dbPath = "data/spending.db"
		}
	}

	st, err := store.Open(dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "Error: opening database %q: %v\n", dbPath, err)
		return 1
	}
	defer st.Close()

	pipeline := enrich.NewPipeline(st, nil, cfg.OwnerNames)
	if err := pipeline.RecomputeAll(ctx); err != nil {
		fmt.Fprintf(stderr, "Error: during recompute: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, "Enrichment and categorization recomputed successfully.")
	return 0
}

func formatRupiah(minor int64) string {
	negative := false
	if minor < 0 {
		negative = true
		minor = -minor
	}
	whole := minor / 100
	cents := minor % 100

	str := strconv.FormatInt(whole, 10)
	n := len(str)
	if n > 3 {
		var b strings.Builder
		rem := n % 3
		if rem > 0 {
			b.WriteString(str[:rem])
		}
		for i := rem; i < n; i += 3 {
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(str[i : i+3])
		}
		str = b.String()
	}

	res := fmt.Sprintf("Rp %s,%02d", str, cents)
	if negative {
		return "-" + res
	}
	return res
}
