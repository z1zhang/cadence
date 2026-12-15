//go:build integration

package dictionary_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestDictionaryKindsAndTags covers the typed dictionary API and the shared
// tag links for subscriptions and equipment.
func TestDictionaryKindsAndTags(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Defaults: 9 + 9 categories and six seeded purchase channels.
	status, body := c.Do("GET", s.URL+"/api/v1/dictionary", nil, nil)
	require.Equal(t, 200, status, "dictionary: %v", body)
	items := body["items"].([]any)
	require.Len(t, items, 24, "18 category defaults + 6 purchase channels")

	status, body = c.Do("GET", s.URL+"/api/v1/dictionary?kind=purchase_channel", nil, nil)
	require.Equal(t, 200, status, "channels: %v", body)
	channels := body["items"].([]any)
	require.Len(t, channels, 6)
	require.Equal(t, "京东", channels[0].(map[string]any)["name"])

	// Flat kinds reject a parent.
	status, body = c.Do("POST", s.URL+"/api/v1/dictionary", map[string]any{
		"kind": "brand", "name": "Sony",
	}, nil)
	require.Equal(t, 201, status, "brand: %v", body)
	brand := body["item"].(map[string]any)
	brandID := brand["id"].(string)
	require.Equal(t, "brand", brand["kind"])

	status, body = c.Do("POST", s.URL+"/api/v1/dictionary", map[string]any{
		"kind": "tag", "name": "Bad tag", "parent_id": brandID,
	}, nil)
	require.Equal(t, 400, status, "flat kinds reject parents: %v", body)

	// Equipment resolves brand/channel/bundle names into dictionary ids and
	// stores tags.
	status, body = c.Do("POST", s.URL+"/api/v1/equipment", map[string]any{
		"name": "Dictionary Phone", "purchase_date": "2025-01-01",
		"purchase_price": "10", "currency": "USD",
		"brand": "Sony", "vendor": "京东", "bundle_name": "Kit",
		"tags": []string{"工作", "新标签"},
	}, nil)
	require.Equal(t, 201, status, "equipment: %v", body)
	equipment := body["equipment"].(map[string]any)
	require.Equal(t, "Sony", equipment["brand"])
	require.Equal(t, "京东", equipment["vendor"])
	require.Equal(t, "Kit", equipment["bundle_name"])
	require.ElementsMatch(t, []any{"工作", "新标签"}, equipment["tags"])
	equipmentID := equipment["id"].(string)

	// Subscriptions share the same tag dictionary kind.
	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Dictionary Sub", "amount": "5", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month",
		"start_date": "2025-01-01", "tags": []string{"工作"},
	}, nil)
	require.Equal(t, 201, status, "subscription: %v", body)
	require.ElementsMatch(t, []any{"工作"}, body["subscription"].(map[string]any)["tags"])

	// Tag usage counts both assets.
	status, body = c.Do("GET", s.URL+"/api/v1/dictionary?kind=tag", nil, nil)
	require.Equal(t, 200, status, "tags: %v", body)
	tagCounts := map[string]float64{}
	var workTagID string
	for _, raw := range body["items"].([]any) {
		item := raw.(map[string]any)
		tagCounts[item["name"].(string)] = item["item_count"].(float64)
		if item["name"] == "工作" {
			workTagID = item["id"].(string)
		}
	}
	require.Equal(t, float64(2), tagCounts["工作"], "tag used by equipment and subscription")
	require.Equal(t, float64(1), tagCounts["新标签"])

	// Renaming a brand changes what every linked equipment row returns.
	status, body = c.Do("PATCH", s.URL+"/api/v1/dictionary/"+brandID, map[string]any{
		"name": "Sony Group",
	}, nil)
	require.Equal(t, 200, status, "rename brand: %v", body)
	require.Equal(t, "Sony Group", body["item"].(map[string]any)["name"])

	status, body = c.Do("GET", s.URL+"/api/v1/equipment/"+equipmentID, nil, nil)
	require.Equal(t, 200, status, "equipment after brand rename: %v", body)
	require.Equal(t, "Sony Group", body["equipment"].(map[string]any)["brand"])

	// Deleting a tag removes it from both assets.
	require.NotEmpty(t, workTagID)
	status, body = c.Do("DELETE", s.URL+"/api/v1/dictionary/"+workTagID, nil, nil)
	require.Equal(t, 200, status, "delete tag: %v", body)

	status, body = c.Do("GET", s.URL+"/api/v1/equipment/"+equipmentID, nil, nil)
	require.Equal(t, 200, status, "equipment after tag delete: %v", body)
	require.Equal(t, []any{"新标签"}, body["equipment"].(map[string]any)["tags"])

	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions?page_size=100", nil, nil)
	require.Equal(t, 200, status, "subscriptions after tag delete: %v", body)
	subs := body["subscriptions"].([]any)
	require.Len(t, subs, 1)
	require.Empty(t, subs[0].(map[string]any)["tags"])

	// Bad kind filters are rejected.
	status, _ = c.Do("GET", s.URL+"/api/v1/dictionary?kind=unknown", nil, nil)
	require.Equal(t, 400, status)
}

// TestEquipmentDeleteRemovesTagLinks verifies the polymorphic tag link cleanup
// now that target_id has no foreign key on equipment.
func TestEquipmentDeleteRemovesTagLinks(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("POST", s.URL+"/api/v1/equipment", map[string]any{
		"name": "Delete Me", "purchase_date": "2025-01-01",
		"purchase_price": "10", "currency": "USD",
		"tags": []string{"cleanup-tag"},
	}, nil)
	require.Equal(t, 201, status, "equipment: %v", body)
	equipmentID := body["equipment"].(map[string]any)["id"].(string)

	status, body = c.Do("GET", s.URL+"/api/v1/dictionary?kind=tag", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, float64(1), tagItemCount(body, "cleanup-tag"))

	status, _ = c.Do("DELETE", s.URL+"/api/v1/equipment/"+equipmentID, nil, nil)
	require.Equal(t, 204, status)

	status, body = c.Do("GET", s.URL+"/api/v1/dictionary?kind=tag", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, float64(0), tagItemCount(body, "cleanup-tag"))
}

func tagItemCount(body map[string]any, name string) float64 {
	for _, raw := range body["items"].([]any) {
		item := raw.(map[string]any)
		if item["name"] == name {
			return item["item_count"].(float64)
		}
	}
	return -1
}
