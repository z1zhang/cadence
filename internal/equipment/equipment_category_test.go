//go:build integration

package equipment_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestEquipmentCategoryHierarchy: equipment categories nest two levels deep
// like subscription categories; filtering by the parent includes children.
func TestEquipmentCategoryHierarchy(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, resp := c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "数码", "icon": "package", "scope": "equipment",
	}, nil)
	require.Equal(t, 201, status, "parent: %v", resp)
	parent := resp["category"].(map[string]any)
	parentID := parent["id"].(string)
	require.Nil(t, parent["parent_id"])

	status, resp = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "手机", "icon": "smartphone", "scope": "equipment", "parent_id": parentID,
	}, nil)
	require.Equal(t, 201, status, "child: %v", resp)
	child := resp["category"].(map[string]any)
	childID := child["id"].(string)
	require.Equal(t, parentID, child["parent_id"])

	// A subscription category must not become an equipment parent.
	status, resp = c.Do("GET", s.URL+"/api/v1/categories?scope=subscription", nil, nil)
	require.Equal(t, 200, status)
	subCatID := resp["categories"].([]any)[0].(map[string]any)["id"].(string)
	status, resp = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "手机", "scope": "equipment", "parent_id": subCatID,
	}, nil)
	require.Equal(t, 400, status, "cross-scope parent: %v", resp)

	// One item in the child category.
	status, resp = c.Do("POST", s.URL+"/api/v1/equipment", map[string]any{
		"name": "Phone X", "category_id": childID,
		"purchase_date": "2026-01-01", "purchase_price": "100", "currency": "USD",
	}, nil)
	require.Equal(t, 201, status, "create equipment: %v", resp)
	require.Equal(t, "手机", resp["equipment"].(map[string]any)["category_name"])

	// Parent umbrella includes the child's item; exact does not.
	status, resp = c.Do("GET", s.URL+"/api/v1/equipment?category_id="+parentID, nil, nil)
	require.Equal(t, 200, status)
	require.Len(t, resp["equipment"].([]any), 1, "parent filter includes children")

	status, resp = c.Do("GET", s.URL+"/api/v1/equipment?category_id="+parentID+"&exact=true", nil, nil)
	require.Equal(t, 200, status)
	require.Empty(t, resp["equipment"], "exact filter ignores children")

	// Multi-select: repeating category_id unions the selected categories.
	status, resp = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Standalone", "scope": "equipment",
	}, nil)
	require.Equal(t, 201, status, "standalone: %v", resp)
	standaloneID := resp["category"].(map[string]any)["id"].(string)
	status, resp = c.Do("POST", s.URL+"/api/v1/equipment", map[string]any{
		"name": "Other Thing", "category_id": standaloneID,
		"purchase_date": "2026-01-02", "purchase_price": "50", "currency": "USD",
	}, nil)
	require.Equal(t, 201, status, "create standalone equipment: %v", resp)

	status, resp = c.Do("GET",
		s.URL+"/api/v1/equipment?category_id="+parentID+"&category_id="+standaloneID, nil, nil)
	require.Equal(t, 200, status)
	require.Len(t, resp["equipment"].([]any), 2, "multi-select unions categories")

	status, resp = c.Do("GET",
		s.URL+"/api/v1/equipment?category_id="+parentID+"&category_id="+standaloneID+"&exact=true", nil, nil)
	require.Equal(t, 200, status)
	require.Len(t, resp["equipment"].([]any), 1, "exact ignores the parent's child")

	// Deleting the parent promotes the child to top level (existing FK rule).
	status, _ = c.Do("DELETE", s.URL+"/api/v1/categories/"+parentID, nil, nil)
	require.Equal(t, 200, status)
	status, resp = c.Do("GET", s.URL+"/api/v1/categories?scope=equipment", nil, nil)
	require.Equal(t, 200, status)
	var promoted map[string]any
	for _, raw := range resp["categories"].([]any) {
		cat := raw.(map[string]any)
		if cat["id"] == childID {
			promoted = cat
		}
	}
	require.NotNil(t, promoted)
	require.Nil(t, promoted["parent_id"], "child becomes top-level after deleting the parent")
}
