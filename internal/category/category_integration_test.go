//go:build integration

package category_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"subtrack/internal/testsupport"
)

// TestCategoryCRUD covers the workspace-scoped happy path.
func TestCategoryCRUD(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Seeded defaults are visible.
	status, body := c.Do("GET", s.URL+"/api/v1/categories", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	list := body["categories"].([]any)
	require.Len(t, list, 9, "default categories")

	// Create.
	status, body = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Gaming", "icon": "gamepad", "color": "#ff0000", "sort_order": 50,
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	cat := body["category"].(map[string]any)
	require.Equal(t, "Gaming", cat["name"])
	require.Equal(t, false, cat["is_system"])
	id := cat["id"].(string)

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

	// Count back at 9.
	status, body = c.Do("GET", s.URL+"/api/v1/categories", nil, nil)
	require.Equal(t, 200, status)
	require.Len(t, body["categories"].([]any), 9)
}

// TestCategoryWorkspaceIsolation is the plan's top-priority test (§11):
// user B must not reach user A's data by ID, by URL or by pinning A's
// workspace.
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
