package main

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"time"
)

type PaymentTotal struct {
	Method string `json:"method"`
	Amount int64  `json:"amount"`
}

type DayTotal struct {
	Date    string `json:"date"`
	Revenue int64  `json:"revenue"`
	Profit  int64  `json:"profit"`
}

// Dates are Lagos dates (UTC+1), written like 2026-10-24.
func lagosDate(t time.Time) string { return t.UTC().Add(time.Hour).Format("2006-01-02") }

func rangeParams(r *http.Request) (string, string, bool) {
	today := lagosDate(time.Now())
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" {
		from = today
	}
	if to == "" {
		to = today
	}
	_, e1 := time.Parse("2006-01-02", from)
	_, e2 := time.Parse("2006-01-02", to)
	return from, to, e1 == nil && e2 == nil && from <= to
}

func productsInRange(storeID int64, from, to string) ([]TopProduct, error) {
	rows, err := db.Query(`SELECT p.name, SUM(si.qty), SUM(si.qty * (si.unit_price - si.unit_cost))
		FROM sale_items si
		JOIN products p ON p.id = si.product_id
		JOIN sales s ON s.id = si.sale_id
		WHERE s.status = 'completed' AND s.store_id = ?
		AND date(s.created_at, '+1 hour') BETWEEN ? AND ?
		GROUP BY p.id ORDER BY SUM(si.qty) DESC`, storeID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TopProduct{}
	for rows.Next() {
		var t TopProduct
		if err := rows.Scan(&t.Name, &t.Units, &t.Profit); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func paymentsInRange(storeID int64, from, to string) ([]PaymentTotal, error) {
	rows, err := db.Query(`SELECT p.payment_method, SUM(p.amount)
		FROM sale_payments p
		JOIN sales s ON s.id = p.sale_id
		WHERE s.status = 'completed' AND s.store_id = ?
		AND date(p.created_at, '+1 hour') BETWEEN ? AND ?
		GROUP BY p.payment_method ORDER BY SUM(p.amount) DESC`, storeID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PaymentTotal{}
	for rows.Next() {
		var p PaymentTotal
		if err := rows.Scan(&p.Method, &p.Amount); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func daysInRange(storeID int64, from, to string) ([]DayTotal, error) {
	rows, err := db.Query(`SELECT date(s.created_at, '+1 hour'),
			SUM(si.qty * si.unit_price),
			SUM(si.qty * (si.unit_price - si.unit_cost))
		FROM sales s JOIN sale_items si ON si.sale_id = s.id
		WHERE s.status = 'completed' AND s.store_id = ?
		AND date(s.created_at, '+1 hour') BETWEEN ? AND ?
		GROUP BY date(s.created_at, '+1 hour') ORDER BY 1 DESC`, storeID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DayTotal{}
	for rows.Next() {
		var d DayTotal
		if err := rows.Scan(&d.Date, &d.Revenue, &d.Profit); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func rangeReport(w http.ResponseWriter, r *http.Request) {
	storeID := currentUser(r).StoreID
	from, to, ok := rangeParams(r)
	if !ok {
		http.Error(w, "dates must look like 2026-10-01, and from must not be after to", 400)
		return
	}

	var revenue, profit, expenses int64
	var count, voided int
	var products, top []TopProduct
	var pays []PaymentTotal
	var days []DayTotal
	var cashReceived, transferReceived, posReceived, changePaid int64
	err := retryDatabaseRead("GET /reports/range", func() error {
		revenue, profit, expenses, count, voided = 0, 0, 0, 0, 0
		cashReceived, transferReceived, posReceived, changePaid = 0, 0, 0, 0
		products, top, pays, days = nil, nil, nil, nil
		err := db.QueryRow(`SELECT
			COALESCE(SUM(si.qty * si.unit_price), 0),
			COALESCE(SUM(si.qty * (si.unit_price - si.unit_cost)), 0),
			COUNT(DISTINCT s.id)
		FROM sales s JOIN sale_items si ON si.sale_id = s.id
		WHERE s.status = 'completed' AND s.store_id = ?
		AND date(s.created_at, '+1 hour') BETWEEN ? AND ?`,
			storeID, from, to).Scan(&revenue, &profit, &count)
		if err != nil {
			return err
		}
		err = db.QueryRow(`SELECT COALESCE(SUM(amount), 0) FROM expenses
		WHERE status = 'approved'
		AND date(created_at, '+1 hour') BETWEEN ? AND ? AND store_id = ?`, from, to, storeID).Scan(&expenses)
		if err != nil {
			return err
		}
		err = db.QueryRow(`SELECT COUNT(*) FROM sales
		WHERE status = 'voided' AND date(created_at, '+1 hour') BETWEEN ? AND ? AND store_id = ?`, from, to, storeID).Scan(&voided)
		if err != nil {
			return err
		}
		products, err = productsInRange(storeID, from, to)
		if err != nil {
			return err
		}
		top = products
		if len(top) > 10 {
			top = top[:10]
		}
		pays, err = paymentsInRange(storeID, from, to)
		if err != nil {
			return err
		}
		days, err = daysInRange(storeID, from, to)
		if err != nil {
			return err
		}

		return db.QueryRow(`SELECT
		COALESCE(SUM(CASE WHEN p.payment_method = 'cash' THEN p.amount ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN p.payment_method = 'transfer' THEN p.amount ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN p.payment_method = 'pos' THEN p.amount ELSE 0 END), 0),
		COALESCE(SUM(p.change_given), 0)
		FROM sale_payments p
		JOIN sales s ON s.id = p.sale_id
		WHERE s.status = 'completed' AND date(p.created_at, '+1 hour') BETWEEN ? AND ?
		AND s.store_id = ?`,
			from, to, storeID).Scan(&cashReceived, &transferReceived, &posReceived, &changePaid)
	})
	if err != nil {
		writeDatabaseFailure(w, "GET /reports/range", err)
		return
	}

	writeJSON(w, 200, map[string]any{
		"from":              from,
		"to":                to,
		"revenue":           revenue,
		"profit":            profit,
		"expenses":          expenses,
		"net_profit":        profit - expenses,
		"sales_count":       count,
		"voided_count":      voided,
		"products":          products,
		"top_products":      top,
		"payments":          pays,
		"cash_received":     cashReceived,
		"transfer_received": transferReceived,
		"pos_received":      posReceived,
		"cash_change_paid":  changePaid,
		"cash_drawer_net":   cashReceived - changePaid,
		"days":              days,
	})
}

// Stops spreadsheet programs from running a cell that starts with = + - or @.
func safeCell(s string) string {
	if s != "" && (s[0] == '=' || s[0] == '+' || s[0] == '-' || s[0] == '@') {
		return "'" + s
	}
	return s
}

func exportCSV(w http.ResponseWriter, r *http.Request) {
	storeID := currentUser(r).StoreID
	from, to, ok := rangeParams(r)
	if !ok {
		http.Error(w, "dates must look like 2026-10-01, and from must not be after to", 400)
		return
	}
	type exportRow struct {
		id, total, profit              int64
		created, items, method, status string
	}
	var exportRows []exportRow
	err := retryDatabaseRead("GET /reports/export", func() error {
		exportRows = nil
		rows, err := db.Query(`SELECT s.id, s.created_at, s.total,
			SUM(si.qty * (si.unit_price - si.unit_cost)),
			GROUP_CONCAT(p.name || ' x' || si.qty, ', '),
			s.payment_method, s.status
		FROM sales s
		JOIN sale_items si ON si.sale_id = s.id
		JOIN products p ON p.id = si.product_id
		WHERE s.store_id = ? AND date(s.created_at, '+1 hour') BETWEEN ? AND ?
		GROUP BY s.id ORDER BY s.id`, storeID, from, to)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row exportRow
			if err := rows.Scan(&row.id, &row.created, &row.total, &row.profit, &row.items, &row.method, &row.status); err != nil {
				return err
			}
			exportRows = append(exportRows, row)
		}
		return rows.Err()
	})
	if err != nil {
		writeDatabaseFailure(w, "GET /reports/export", err)
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="sales-%s-to-%s.csv"`, from, to))
	cw := csv.NewWriter(w)
	cw.Write([]string{"Receipt", "Date and time (Lagos)", "Items", "Paid by", "Status", "Total (NGN)", "Profit (NGN)"})
	for _, row := range exportRows {
		shown := row.created
		if t, err := time.Parse("2006-01-02 15:04:05", row.created); err == nil {
			shown = t.Add(time.Hour).Format("2006-01-02 15:04")
		}
		cw.Write([]string{
			fmt.Sprint(row.id), shown, safeCell(row.items), row.method, row.status,
			fmt.Sprintf("%.2f", float64(row.total)/100),
			fmt.Sprintf("%.2f", float64(row.profit)/100),
		})
	}
	cw.Flush()
}
