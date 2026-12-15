//go:build integration

package dictionary_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestCategoryCRUD covers the workspace-scoped happy path.
func TestCategoryCRUD(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Seeded defaults are visible: 9 subscription + 9 equipment.
	status, body := c.Do("GET", s.URL+"/api/v1/categories", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	list := body["categories"].([]any)
	require.Len(t, list, 18, "default categories (9 per scope)")

	status, body = c.Do("GET", s.URL+"/api/v1/categories?scope=equipment", nil, nil)
	require.Equal(t, 200, status, "equipment scope: %v", body)
	require.Len(t, body["categories"].([]any), 9, "default equipment categories")

	status, body = c.Do("GET", s.URL+"/api/v1/categories?scope=subscription", nil, nil)
	require.Equal(t, 200, status, "subscription scope: %v", body)
	require.Len(t, body["categories"].([]any), 9, "default subscription categories")

	// Create.
	status, body = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Gaming", "icon": "gamepad", "color": "#ff0000", "sort_order": 50,
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	cat := body["category"].(map[string]any)
	require.Equal(t, "Gaming", cat["name"])
	require.Equal(t, false, cat["is_system"])
	id := cat["id"].(string)

	// A subscription linked to the category is reflected in the list's
	// subscription_count, and archiving it clears the count again.
	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Game Pass", "amount": "9.99", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month",
		"start_date": "2025-01-01", "category_id": id,
	}, nil)
	require.Equal(t, 201, status, "create subscription: %v", body)
	subID := body["subscription"].(map[string]any)["id"].(string)

	countFor := func(categoryID string) float64 {
		t.Helper()
		status, body := c.Do("GET", s.URL+"/api/v1/categories", nil, nil)
		require.Equal(t, 200, status, "list categories: %v", body)
		for _, raw := range body["categories"].([]any) {
			cat := raw.(map[string]any)
			if cat["id"] == categoryID {
				return cat["item_count"].(float64)
			}
		}
		t.Fatalf("category %s missing from list", categoryID)
		return -1
	}
	require.Equal(t, float64(1), countFor(id), "count after assigning a subscription")

	status, body = c.Do("DELETE", s.URL+"/api/v1/subscriptions/"+subID, nil, nil)
	require.Equal(t, 200, status, "archive subscription: %v", body)
	require.Equal(t, float64(0), countFor(id), "count after archiving the subscription")

	// Duplicate name -> 409 (unique (workspace_id, name)).
	status, body = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Gaming",
	}, nil)
	require.Equal(t, 409, status, "body: %v", body)

	// Update.
	status, body = c.Do("PATCH", s.URL+"/api/v1/categories/"+id, map[string]any{
		"name": "Gaming & Media", "color": "#00ff00",
	}, nil)
	require.Equal(t, 200, status, "body: %v", body)
	require.Equal(t, "Gaming & Media", body["category"].(map[string]any)["name"])
	// Icon/sort preserved from before.
	require.Equal(t, "gamepad", body["category"].(map[string]any)["icon"])

	// Validation errors.
	status, body = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "",
	}, nil)
	require.Equal(t, 400, status, "body: %v", body)

	// Delete.
	status, body = c.Do("DELETE", s.URL+"/api/v1/categories/"+id, nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	status, body = c.Do("DELETE", s.URL+"/api/v1/categories/"+id, nil, nil)
	require.Equal(t, 404, status, "second delete: %v", body)

	// Back to the seeded 18 (both scopes).
	status, body = c.Do("GET", s.URL+"/api/v1/categories", nil, nil)
	require.Equal(t, 200, status)
	require.Len(t, body["categories"].([]any), 18)
}

// TestCategoryWorkspaceIsolation is the plan's top-priority test (§11):
// user B must not reach user A's data by ID, by URL or by pinning A's
// workspace.
// TestCategoryHierarchy covers the two-level tree: children belong to a
// top-level parent, deeper nesting is rejected, filtering by the parent
// includes children, and deleting the parent keeps the children (they
// become top-level).
func TestCategoryHierarchy(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Infrastructure",
	}, nil)
	require.Equal(t, 201, status, "create parent: %v", body)
	parent := body["category"].(map[string]any)
	require.Nil(t, parent["parent_id"], "a new category is top-level")
	parentID := parent["id"].(string)

	status, body = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Domains", "parent_id": parentID,
	}, nil)
	require.Equal(t, 201, status, "create child: %v", body)
	child := body["category"].(map[string]any)
	require.Equal(t, parentID, child["parent_id"])
	childID := child["id"].(string)

	// A child cannot itself be a parent (two levels only).
	status, body = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Nested", "parent_id": childID,
	}, nil)
	require.Equal(t, 400, status, "grandchild must fail: %v", body)

	// A category cannot be its own parent.
	status, body = c.Do("PATCH", s.URL+"/api/v1/categories/"+parentID, map[string]any{
		"parent_id": parentID,
	}, nil)
	require.Equal(t, 400, status, "self parent must fail: %v", body)

	// A parent that already has children cannot move under another one.
	status, body = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Tools Group",
	}, nil)
	require.Equal(t, 201, status, "create sibling parent: %v", body)
	otherID := body["category"].(map[string]any)["id"].(string)
	status, body = c.Do("PATCH", s.URL+"/api/v1/categories/"+parentID, map[string]any{
		"parent_id": otherID,
	}, nil)
	require.Equal(t, 400, status, "parent with children must not nest: %v", body)

	// Subscriptions on the parent and on the child.
	mkSub := func(name, categoryID string) {
		t.Helper()
		st, b := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
			"name": name, "amount": "10.00", "currency": "USD",
			"billing_interval": 1, "billing_unit": "month",
			"start_date": "2026-01-01", "category_id": categoryID,
		}, nil)
		require.Equal(t, 201, st, "create subscription: %v", b)
	}
	mkSub("Umbrella", parentID)
	mkSub("Registrar", childID)

	// Filtering by the parent includes the child's subscriptions.
	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions?category_id="+parentID, nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 2, int(body["total"].(float64)), "parent filter must include children")

	// exact=true keeps the strict match.
	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions?category_id="+parentID+"&exact=true", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 1, int(body["total"].(float64)), "exact filter must exclude children")

	// Deleting the parent keeps the child and promotes it to top level.
	status, body = c.Do("DELETE", s.URL+"/api/v1/categories/"+parentID, nil, nil)
	require.Equal(t, 200, status, "delete parent: %v", body)
	status, body = c.Do("GET", s.URL+"/api/v1/categories", nil, nil)
	require.Equal(t, 200, status)
	found := false
	for _, raw := range body["categories"].([]any) {
		row := raw.(map[string]any)
		if row["id"] == childID {
			found = true
			require.Nil(t, row["parent_id"], "orphaned child becomes top level")
		}
	}
	require.True(t, found, "deleting a parent must not delete its children")
}

func TestCategoryWorkspaceIsolation(t *testing.T) {
	s := testsupport.NewServer(t)
	alice, _ := testsupport.RegisterUser(t, s)
	bob, _ := testsupport.RegisterUser(t, s)

	// Alice creates a category.
	status, body := alice.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Alice Private", "color": "#123456",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	aliceCatID := body["category"].(map[string]any)["id"].(string)
	aliceWsID := body["category"].(map[string]any)["workspace_id"].(string)

	// Bob has none of Alice's categories in his list.
	status, body = bob.Do("GET", s.URL+"/api/v1/categories", nil, nil)
	require.Equal(t, 200, status)
	for _, raw := range body["categories"].([]any) {
		require.NotEqual(t, aliceCatID, raw.(map[string]any)["id"],
			"Bob's list leaked Alice's category")
	}

	// Direct access by ID -> 404 (not 403: existence must not leak).
	// (GET /categories/{id} is not part of the API surface — §8.5.)
	status, body = bob.Do("PATCH", s.URL+"/api/v1/categories/"+aliceCatID, map[string]any{}, nil)
	require.Equal(t, 404, status, "PATCH by foreign ID: %v", body)
	status, body = bob.Do("DELETE", s.URL+"/api/v1/categories/"+aliceCatID, nil, nil)
	require.Equal(t, 404, status, "DELETE by foreign ID: %v", body)

	// Bob cannot create inside Alice's workspace by pinning the header —
	// membership is verified server-side.
	status, body = bob.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Sneaky",
	}, map[string]string{"X-Workspace-ID": aliceWsID})
	require.Equal(t, 403, status, "pinned foreign workspace: %v", body)

	// Bob cannot read Alice's scope at all.
	status, body = bob.Do("GET", s.URL+"/api/v1/workspaces/current", nil,
		map[string]string{"X-Workspace-ID": aliceWsID})
	require.Equal(t, 403, status, "foreign workspace current: %v", body)

	// Sanity: Alice still sees and updates her category.
	status, body = alice.Do("GET", s.URL+"/api/v1/categories", nil, nil)
	require.Equal(t, 200, status)
	found := false
	for _, raw := range body["categories"].([]any) {
		if raw.(map[string]any)["id"] == aliceCatID {
			found = true
		}
	}
	require.True(t, found, "Alice lost her own category")
}
