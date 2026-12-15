//go:build integration

package importexport_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestImportCategoryHierarchy: a custom equipment parent and child survive an
// export/import round trip with the parent link intact and the right scope.
func TestImportCategoryHierarchy(t *testing.T) {
	s := testsupport.NewServer(t)
	src, _ := testsupport.RegisterUser(t, s)
	dst, _ := testsupport.RegisterUser(t, s)

	status, body := src.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "配件", "icon": "box", "scope": "equipment",
	}, nil)
	require.Equal(t, 201, status, "parent: %v", body)
	parentID := body["category"].(map[string]any)["id"].(string)

	status, body = src.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "耳机", "icon": "headphones", "scope": "equipment", "parent_id": parentID,
	}, nil)
	require.Equal(t, 201, status, "child: %v", body)

	status, exported := src.Do("GET", s.URL+"/api/v1/import-export/export", nil, nil)
	require.Equal(t, 200, status, "export: %v", exported)
	payload, err := json.Marshal(exported)
	require.NoError(t, err)

	status, body = dst.Do("POST", s.URL+"/api/v1/import-export/import", json.RawMessage(payload), nil)
	require.Equal(t, 200, status, "import: %v", body)

	status, body = dst.Do("GET", s.URL+"/api/v1/categories?scope=equipment", nil, nil)
	require.Equal(t, 200, status)
	var importedParentID, importedChildID, importedChildParent string
	for _, raw := range body["categories"].([]any) {
		cat := raw.(map[string]any)
		switch cat["name"] {
		case "配件":
			importedParentID = cat["id"].(string)
			require.Equal(t, "equipment", cat["scope"])
		case "耳机":
			importedChildID = cat["id"].(string)
			importedChildParent, _ = cat["parent_id"].(string)
			require.Equal(t, "equipment", cat["scope"])
		}
	}
	require.NotEmpty(t, importedParentID)
	require.NotEmpty(t, importedChildID)
	require.Equal(t, importedParentID, importedChildParent, "child keeps its parent")
}
