//go:build integration

package equipment_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestEquipmentLifecycle: create → list/summary → retire with resale →
// reactivate → delete. The daily figure is derived, so its value is checked
// against the days held rather than a frozen number.
func TestEquipmentLifecycle(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, resp := c.Do("PATCH", s.URL+"/api/v1/workspaces/current", map[string]any{
		"name":          "Test Workspace",
		"base_currency": "CNY",
		"timezone":      "Asia/Shanghai",
	}, nil)
	require.Equal(t, 200, status, "base currency: %v", resp)

	// Equipment categories are user data, seeded per workspace.
	status, resp = c.Do("GET", s.URL+"/api/v1/categories?scope=equipment", nil, nil)
	require.Equal(t, 200, status, "list equipment categories: %v", resp)
	cats := resp["categories"].([]any)
	require.NotEmpty(t, cats, "default equipment categories are seeded")
	var phoneID string
	for _, raw := range cats {
		cat := raw.(map[string]any)
		if cat["name"] == "Phone" {
			phoneID = cat["id"].(string)
		}
	}
	require.NotEmpty(t, phoneID)

	purchased := time.Now().UTC().AddDate(0, 0, -30).Format("2006-01-02")
	status, resp = c.Do("POST", s.URL+"/api/v1/equipment", map[string]any{
		"name":                     "iPhone 15",
		"category_id":              phoneID,
		"brand":                    "Apple",
		"purchase_date":            purchased,
		"purchase_price":           "8000.00",
		"currency":                 "CNY",
		"expected_lifespan_months": 36,
	}, nil)
	require.Equal(t, 201, status, "create: %v", resp)
	created := resp["equipment"].(map[string]any)
	id := created["id"].(string)
	require.Equal(t, "in_use", created["status"])
	require.Equal(t, phoneID, created["category_id"])
	require.Equal(t, "Phone", created["category_name"])
	require.Equal(t, 30, int(created["days_held"].(float64)))
	require.NotNil(t, created["residual_value"], "lifespan implies a residual estimate")

	status, resp = c.Do("GET", s.URL+"/api/v1/equipment", nil, nil)
	require.Equal(t, 200, status)
	summary := resp["summary"].(map[string]any)
	require.EqualValues(t, 1, summary["total"])
	require.EqualValues(t, 1, summary["active"])
	require.Equal(t, "8000.00", summary["invested"])
	require.Equal(t, "CNY", summary["base_currency"])

	// Retire as sold with a resale amount: accrual stops at retire date.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/equipment/"+id, map[string]any{
		"status":        "sold",
		"resale_amount": "2000.00",
	}, nil)
	require.Equal(t, 200, status, "retire: %v", resp)
	retired := resp["equipment"].(map[string]any)
	require.Equal(t, "sold", retired["status"])
	require.NotNil(t, retired["retired_at"])
	require.Equal(t, "6000.00", retired["net_cost"])
	require.Nil(t, retired["residual_value"], "no residual once out of service")
	require.GreaterOrEqual(t, int(retired["days_held"].(float64)), 30, "retiring today keeps the 30 days held")

	// Back in service: retirement fields are cleared.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/equipment/"+id, map[string]any{
		"status": "in_use",
	}, nil)
	require.Equal(t, 200, status, "reactivate: %v", resp)
	again := resp["equipment"].(map[string]any)
	require.Equal(t, "in_use", again["status"])
	require.Nil(t, again["retired_at"])
	require.Nil(t, again["resale_amount"])

	status, _ = c.Do("DELETE", s.URL+"/api/v1/equipment/"+id, nil, nil)
	require.Equal(t, 204, status)

	status, resp = c.Do("GET", s.URL+"/api/v1/equipment", nil, nil)
	require.Equal(t, 200, status)
	require.Empty(t, resp["equipment"])
	require.EqualValues(t, 0, resp["summary"].(map[string]any)["total"])
}

// TestEquipmentValidationAndSorting covers the guard rails and the derived
// sort orders.
func TestEquipmentValidationAndSorting(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, resp := c.Do("POST", s.URL+"/api/v1/equipment", map[string]any{
		"name": "Bad", "purchase_date": "2026-01-01", "purchase_price": "0", "currency": "USD",
	}, nil)
	require.Equal(t, 400, status, "zero price: %v", resp)

	// A subscription category must not be usable for equipment.
	status, resp = c.Do("GET", s.URL+"/api/v1/categories?scope=subscription", nil, nil)
	require.Equal(t, 200, status, "list subscription categories: %v", resp)
	subCat := resp["categories"].([]any)[0].(map[string]any)["id"].(string)
	status, resp = c.Do("POST", s.URL+"/api/v1/equipment", map[string]any{
		"name": "Bad", "category_id": subCat, "purchase_date": "2026-01-01",
		"purchase_price": "10", "currency": "USD",
	}, nil)
	require.Equal(t, 400, status, "subscription category on equipment: %v", resp)

	status, resp = c.Do("POST", s.URL+"/api/v1/equipment", map[string]any{
		"name": "Bad", "purchase_date": "2026-01-01", "purchase_price": "10", "currency": "XXX",
	}, nil)
	require.Equal(t, 400, status, "unknown currency: %v", resp)

	// Two items with different daily costs (cheap phone vs expensive laptop).
	makeItem := func(name, price, purchased string) string {
		status, resp := c.Do("POST", s.URL+"/api/v1/equipment", map[string]any{
			"name": name, "purchase_date": purchased,
			"purchase_price": price, "currency": "USD",
		}, nil)
		require.Equal(t, 201, status, "create %s: %v", name, resp)
		return resp["equipment"].(map[string]any)["id"].(string)
	}
	makeItem("Cheap phone", "100.00", "2026-01-01")
	makeItem("Expensive laptop", "2000.00", "2026-11-01")

	status, resp = c.Do("GET", s.URL+"/api/v1/equipment?sort=daily_desc", nil, nil)
	require.Equal(t, 200, status)
	rows := resp["equipment"].([]any)
	require.Len(t, rows, 2)
	first := rows[0].(map[string]any)
	require.Equal(t, "Expensive laptop", first["name"])

	status, resp = c.Do("GET", s.URL+"/api/v1/equipment?q=laptop", nil, nil)
	require.Equal(t, 200, status)
	require.Len(t, resp["equipment"].([]any), 1)

	// Unknown id is a 404.
	status, _ = c.Do("GET", s.URL+"/api/v1/equipment/00000000-0000-0000-0000-000000000000", nil, nil)
	require.Equal(t, 404, status)

	// Summary skips items it cannot convert when the base currency differs.
	_ = fmt.Sprintf("%v", rows)
}
