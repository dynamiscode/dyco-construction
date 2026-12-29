package inventory

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	catalogmigrations "github.com/dynamiscode/dyco-construction/internal/appmodules/catalog/migrations"
	clientsmigrations "github.com/dynamiscode/dyco-construction/internal/appmodules/clients/migrations"
	coremigrations "github.com/dynamiscode/dyco-construction/internal/appmodules/core/migrations"
	financemigrations "github.com/dynamiscode/dyco-construction/internal/appmodules/finance/migrations"
	inventorymigrations "github.com/dynamiscode/dyco-construction/internal/appmodules/inventory/migrations"
	transactionmigrations "github.com/dynamiscode/dyco-construction/internal/appmodules/transactions/migrations"
	"github.com/dynamiscode/dyco-construction/internal/catalog"
	"github.com/dynamiscode/dyco-construction/internal/finance"
	"github.com/dynamiscode/dyco-construction/internal/identity"
	"github.com/dynamiscode/dyco-construction/internal/platform/config"
	"github.com/dynamiscode/dyco-construction/internal/platform/database"
	"github.com/dynamiscode/dyco-construction/internal/transactions"
)

func TestConsumptionTwoLotsSQLite(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, config.Database{Driver: config.SQLite, SQLitePath: ":memory:", MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = database.MigrateFrom(ctx, db, config.SQLite, coremigrations.Migrations(), clientsmigrations.Migrations(), catalogmigrations.Migrations(), transactionmigrations.Migrations(), financemigrations.Migrations(), inventorymigrations.Migrations()); err != nil {
		t.Fatal(err)
	}
	testConsumptionTwoLots(t, db, config.SQLite)
}

func testConsumptionTwoLots(t *testing.T, db *sql.DB, driver config.DatabaseDriver) {
	t.Helper()
	ctx := context.Background()
	auth, err := identity.NewService(db, driver)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := auth.BootstrapFirstOwner(ctx, identity.BootstrapInput{Email: "fifo-consumption@example.com", Password: "long-enough-password", WorkspaceName: "FIFO consumption"}, identity.AuditContext{})
	if err != nil {
		t.Fatal(err)
	}
	actor, err := auth.Authorize(ctx, owner.UserID, owner.WorkspaceID, identity.ResourcesWrite)
	if err != nil {
		t.Fatal(err)
	}
	category, err := transactions.NewService(db, auth).ChangeCategory(ctx, actor, owner.WorkspaceID, 0, "Supplies", false)
	if err != nil {
		t.Fatal(err)
	}
	supplier, err := finance.NewService(db, auth).CreateSupplier(ctx, actor, owner.WorkspaceID, finance.SupplierInput{Name: "Supplier"})
	if err != nil {
		t.Fatal(err)
	}
	var entry catalog.EntryID
	if err = db.QueryRowContext(ctx, `INSERT INTO catalog_entries(workspace_id,name) VALUES($1,'FIFO item') RETURNING id`, owner.WorkspaceID).Scan(&entry); err != nil {
		t.Fatal(err)
	}
	service := NewService(db, auth)
	t.Run("historical source capacity", func(t *testing.T) {
		var datedEntry catalog.EntryID
		if err := db.QueryRowContext(ctx, `INSERT INTO catalog_entries(workspace_id,name) VALUES($1,'Dated cost item') RETURNING id`, owner.WorkspaceID).Scan(&datedEntry); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Enable(ctx, actor, owner.WorkspaceID, datedEntry, EnableInput{Unit: "pieces", Quantity: 1, EffectiveOn: "2020-01-01", OperationKey: "dated-opening"}); err != nil {
			t.Fatal(err)
		}
		source := func(day string) []LotSourceInput {
			t.Helper()
			var movement int64
			if err := db.QueryRowContext(ctx, `SELECT id FROM inventory_movements WHERE workspace_id=$1 AND entry_id=$2 AND effective_on=$3`, owner.WorkspaceID, datedEntry, day).Scan(&movement); err != nil {
				t.Fatal(err)
			}
			return []LotSourceInput{{MovementID: movement, Quantity: 1}}
		}
		opening := CostLotInput{Quantity: 1, Sources: source("2020-01-01"), UnitCost: "1.00", Currency: "USD", Locale: "en", AcquiredOn: "2020-01-02", Reason: "invoice", Reference: "invoice", OperationKey: "dated-lot", Attested: true, ExpectedRevision: 1}
		first, err := service.RecordCostLot(ctx, actor, owner.WorkspaceID, datedEntry, opening)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = service.Adjust(ctx, actor, owner.WorkspaceID, datedEntry, AdjustInput{Quantity: 1, EffectiveOn: "2020-02-01", Reason: "count", OperationKey: "dated-adjust", ExpectedRevision: 2}); err != nil {
			t.Fatal(err)
		}
		change := CostLotCorrectionInput{Quantity: 1, Sources: source("2020-02-01"), UnitCost: "1.50", Currency: "USD", Locale: "en", AcquiredOn: opening.AcquiredOn, EffectiveOn: "2020-02-01", Reason: "correct source", Reference: "invoice", OperationKey: "dated-change", Attested: true, ExpectedRevision: 3}
		if _, err = service.CorrectCostLot(ctx, actor, owner.WorkspaceID, datedEntry, first.ID, change); err != nil {
			t.Fatal(err)
		}
		available, err := service.GetCostLots(ctx, actor, owner.WorkspaceID, datedEntry)
		if err != nil || len(available.Sources) != 2 || available.Sources[0].MovementID != opening.Sources[0].MovementID || available.Sources[0].AvailableQuantity != 1 || available.Sources[1].AvailableQuantity != 0 {
			t.Fatalf("current availability after correction: %+v %v", available.Sources, err)
		}
		reuse := opening
		reuse.AcquiredOn, reuse.OperationKey, reuse.ExpectedRevision = "2020-01-01", "dated-reuse", 4
		if _, err = service.RecordCostLot(ctx, actor, owner.WorkspaceID, datedEntry, reuse); !errors.Is(err, ErrConflict) {
			t.Fatalf("reuse before release: %v", err)
		}
		reuse.AcquiredOn = change.EffectiveOn
		if _, err = service.RecordCostLot(ctx, actor, owner.WorkspaceID, datedEntry, reuse); err != nil {
			t.Fatalf("reuse on release date: %v", err)
		}
		change.Sources, change.EffectiveOn, change.OperationKey, change.ExpectedRevision = opening.Sources, "2020-01-15", "dated-backdate", 5
		if _, err = service.CorrectCostLot(ctx, actor, owner.WorkspaceID, datedEntry, first.ID, change); !errors.Is(err, ErrConflict) {
			t.Fatalf("correction conflicting after its effective date: %v", err)
		}
		t.Run("export effective provenance", func(t *testing.T) {
			input := ConsumptionInput{Quantity: 1, EffectiveOn: "2020-02-02", Reason: "Use", CategoryID: category.ID.String(), Classification: "variable", ExpectedRevision: 5, OperationKey: "dated-consume"}
			consumed, err := service.Consume(ctx, actor, owner.WorkspaceID, datedEntry, input, 0)
			if err != nil || len(consumed.Amounts) != 1 || consumed.Amounts[0].AmountMinor != 150 {
				t.Fatalf("consume revised lot: %+v %v", consumed, err)
			}
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			setEffective := func(day string) {
				t.Helper()
				if _, err := tx.ExecContext(ctx, `UPDATE inventory_cost_lot_revisions SET effective_on=$3 WHERE workspace_id=$1 AND lot_id=$2 AND revision=2`, owner.WorkspaceID, first.ID, day); err != nil {
					t.Fatal(err)
				}
			}
			setEffective(input.EffectiveOn)
			if _, _, err = service.ExportSection(ctx, tx, actor, owner.WorkspaceID, 100); err != nil {
				t.Fatalf("export with revision effective on movement date: %v", err)
			}
			setEffective("2020-02-03")
			if _, _, err = service.ExportSection(ctx, tx, actor, owner.WorkspaceID, 100); !errors.Is(err, identity.ErrForbidden) {
				t.Fatalf("export with provenance from a future revision: %v", err)
			}
		})
	})
	if _, err = service.Enable(ctx, actor, owner.WorkspaceID, entry, EnableInput{Unit: "pieces", EffectiveOn: "2020-01-01", OperationKey: "opening"}); err != nil {
		t.Fatal(err)
	}
	purchase := PurchaseInput{Quantity: 2, UnitCost: "1.25", Currency: "USD", Locale: "en", EffectiveOn: "2021-01-01", DueOn: "2021-01-01", Reason: "First lot", OperationKey: "first", SupplierID: supplier.ID, CategoryID: category.ID.String(), ExpectedRevision: 1}
	first, err := service.Purchase(ctx, actor, owner.WorkspaceID, entry, purchase)
	if err != nil || first.AccountID != 0 {
		t.Fatalf("credit purchase account: %+v %v", first, err)
	}
	purchase.Quantity, purchase.UnitCost, purchase.EffectiveOn, purchase.DueOn, purchase.Reason, purchase.OperationKey, purchase.ExpectedRevision = 3, "2.50", "2021-01-02", "2021-01-02", "Second lot", "second", 2
	second, err := service.Purchase(ctx, actor, owner.WorkspaceID, entry, purchase)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().UTC().Format("2006-01-02")
	input := ConsumptionInput{Quantity: 3, EffectiveOn: day, Reason: "Use", CategoryID: category.ID.String(), Classification: "variable", ExpectedRevision: 3, OperationKey: "consume"}
	consumed, err := service.Consume(ctx, actor, owner.WorkspaceID, entry, input, 0)
	if err != nil || consumed.Stock.Quantity != 2 || len(consumed.Amounts) != 1 || consumed.Amounts[0].Currency != "USD" || consumed.Amounts[0].AmountMinor != 500 {
		t.Fatalf("consume: %+v %v", consumed, err)
	}
	rows, err := db.QueryContext(ctx, `SELECT lot_id,quantity,unit_cost_minor FROM inventory_cost_allocations WHERE workspace_id=$1 AND entry_id=$2 AND movement_id=$3 ORDER BY recorded_order`, owner.WorkspaceID, entry, consumed.MovementID)
	if err != nil {
		t.Fatal(err)
	}
	var lots [2][3]int64
	index := 0
	for rows.Next() {
		if index == len(lots) {
			rows.Close()
			t.Fatal("unexpected extra allocation")
		}
		if err = rows.Scan(&lots[index][0], &lots[index][1], &lots[index][2]); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		index++
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if index != 2 || lots[0] != [3]int64{first.ID, 2, 125} || lots[1] != [3]int64{second.ID, 1, 250} {
		t.Fatalf("FIFO allocations: %+v", lots)
	}
	replay, err := service.Consume(ctx, actor, owner.WorkspaceID, entry, input, 0)
	if err != nil || replay.ID != consumed.ID {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	correction := ConsumptionInput{EffectiveOn: day, Reason: "Undo", ExpectedRevision: 4, OperationKey: "correction"}
	returned, err := service.Consume(ctx, actor, owner.WorkspaceID, entry, correction, consumed.ID)
	if err != nil || returned.Stock.Quantity != 5 || len(returned.Amounts) != 1 || returned.Amounts[0].AmountMinor != 500 || returned.CorrectionOf != consumed.ID {
		t.Fatalf("correction: %+v %v", returned, err)
	}
	returnedAgain, err := service.Consume(ctx, actor, owner.WorkspaceID, entry, correction, consumed.ID)
	if err != nil || returnedAgain.ID != returned.ID {
		t.Fatalf("correction replay: %+v %v", returnedAgain, err)
	}
	var returnCount, returnQuantity, remainingFirst, remainingSecond int64
	if err = db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM inventory_cost_returns WHERE workspace_id=$1 AND movement_id=$2),(SELECT COALESCE(SUM(quantity),0) FROM inventory_cost_returns WHERE workspace_id=$1 AND movement_id=$2),(SELECT consumed_quantity FROM inventory_purchase_lots WHERE workspace_id=$1 AND purchase_id=$3),(SELECT consumed_quantity FROM inventory_purchase_lots WHERE workspace_id=$1 AND purchase_id=$4)`, owner.WorkspaceID, returned.MovementID, first.ID, second.ID).Scan(&returnCount, &returnQuantity, &remainingFirst, &remainingSecond); err != nil {
		t.Fatal(err)
	}
	if returnCount != 2 || returnQuantity != 3 || remainingFirst != 0 || remainingSecond != 0 {
		t.Fatalf("returns: count=%d quantity=%d consumed=%d/%d", returnCount, returnQuantity, remainingFirst, remainingSecond)
	}
	t.Run("paid purchase account", func(t *testing.T) {
		account, err := finance.NewService(db, auth).Create(ctx, actor, owner.WorkspaceID, finance.CreateInput{Name: "Cash", Currency: "USD", OpeningAmount: "10.00", Locale: "en", OpeningOn: "2020-01-01", OpeningReference: "Opening", OperationKey: "account"})
		if err != nil {
			t.Fatal(err)
		}
		var paidEntry catalog.EntryID
		if err = db.QueryRowContext(ctx, `INSERT INTO catalog_entries(workspace_id,name) VALUES($1,'Paid item') RETURNING id`, owner.WorkspaceID).Scan(&paidEntry); err != nil {
			t.Fatal(err)
		}
		if _, err = service.Enable(ctx, actor, owner.WorkspaceID, paidEntry, EnableInput{Unit: "pieces", EffectiveOn: "2020-01-01", OperationKey: "paid-opening"}); err != nil {
			t.Fatal(err)
		}
		paidInput := purchase
		paidInput.AccountID, paidInput.PaymentMethod, paidInput.DueOn = account.ID, "cash", ""
		paidInput.OperationKey, paidInput.ExpectedRevision = "paid", 1
		paid, err := service.Purchase(ctx, actor, owner.WorkspaceID, paidEntry, paidInput)
		if err != nil || paid.AccountID != account.ID || paid.AccountMovementID == 0 {
			t.Fatalf("paid purchase account: %+v %v", paid, err)
		}
		replay, err := service.Purchase(ctx, actor, owner.WorkspaceID, paidEntry, paidInput)
		if err != nil || replay.ID != paid.ID || replay.AccountID != account.ID || replay.AccountMovementID != paid.AccountMovementID {
			t.Fatalf("paid purchase replay: %+v %v", replay, err)
		}
	})
}
