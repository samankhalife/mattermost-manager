package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

type ProductSeed struct {
	Name, Slug, Description string
	Active                  bool
	Order                   int
	Tags                    []TagSeed
}
type TagSeed struct {
	Name, Slug string
	Active     bool
	Order      int
}

var permissions = []struct{ Name, Slug, Description string }{
	{"View Users", "catalog.users.view", "View Mattermost users section"}, {"Manage Users", "catalog.users.manage", "Manage Mattermost users section"}, {"View Agents", "catalog.agents.view", "View Agents section"}, {"Manage Agents", "catalog.agents.manage", "Manage Agents section"}, {"View Teams", "catalog.teams.view", "View Teams section"}, {"Manage Teams", "catalog.teams.manage", "Manage Teams section"}, {"View Channels", "catalog.channels.view", "View Channels section"}, {"Manage Channels", "catalog.channels.manage", "Manage Channels section"}, {"View Roles", "catalog.roles.view", "View Roles section"}, {"Manage Roles", "catalog.roles.manage", "Manage Roles section"}, {"View Permissions", "catalog.permissions.view", "View Permissions section"}, {"Manage Permissions", "catalog.permissions.manage", "Manage Permissions section"}, {"View Products", "catalog.products.view", "View Products section"}, {"Manage Products", "catalog.products.manage", "Manage Products section"},
	{"View Notifier", "operations.notifier.view", "View Notifier section"}, {"Manage Notifier", "operations.notifier.manage", "Manage Notifier section"}, {"View Archived", "operations.archived.view", "View Archived section"}, {"Manage Archived", "operations.archived.manage", "Manage Archived section"}, {"View Advanced Search", "operations.advanced-search.view", "View Advanced Search section"}, {"Manage Advanced Search", "operations.advanced-search.manage", "Manage Advanced Search section"}, {"View Knowledge Base", "knowledge.knowledge-base.view", "View Knowledge Base section"}, {"Manage Knowledge Base", "knowledge.knowledge-base.manage", "Manage Knowledge Base section"}, {"View Broadcasts", "broadcasts.broadcasts.view", "View Broadcasts section"}, {"Manage Broadcasts", "broadcasts.broadcasts.manage", "Manage Broadcasts section"}, {"View Settings", "broadcasts.settings.view", "View Settings section"}, {"Manage Settings", "broadcasts.settings.manage", "Manage Settings section"},
}

var organizationalTags = []struct{ Name, Description, Color string }{
	{"Development", "Development team", "#3B82F6"}, {"Tier 1", "Tier 1 support", "#10B981"}, {"Tier 2", "Tier 2 support", "#F59E0B"}, {"Team Lead", "Team Lead", "#EF4444"}, {"QC", "Quality Control", "#06B6D4"}, {"Admin", "Only Admin", "#6B7280"},
}

// defaultRolePermissions defines the least privilege access for the built-in roles.
// Admin is intentionally the only role with every permission; super-admin agents
// continue to receive all permissions through the normal access check.
var defaultRolePermissions = map[string][]string{
	"Development": {
		"dashboard.view", "catalog.teams.view", "catalog.teams.manage", "catalog.channels.view", "catalog.channels.manage",
		"catalog.products.view", "catalog.products.manage", "analytics.overview.view", "settings.realtime-ingestion.view",
		"settings.system-health.view", "settings.integrations.view", "settings.integrations.sync",
		"settings.incident-sources.view", "settings.incident-sources.sync",
	},
	"Tier 1": {
		"dashboard.view", "catalog.users.view", "operations.notifier.view", "operations.notifier.manage",
		"operations.archived.view", "operations.advanced-search.view", "knowledge.knowledge-base.view",
	},
	"Tier 2": {
		"dashboard.view", "catalog.users.view", "catalog.teams.view", "catalog.channels.view", "catalog.products.view",
		"operations.notifier.view", "operations.notifier.manage", "operations.archived.view", "operations.advanced-search.view",
		"knowledge.knowledge-base.view", "broadcasts.broadcasts.view", "broadcasts.incidents.view", "broadcasts.incidents.publish",
		"analytics.overview.view", "analytics.performance.view", "surveys.responses.view",
	},
	"Team Lead": {
		"dashboard.view", "catalog.users.view", "catalog.agents.view", "catalog.teams.view", "catalog.channels.view", "catalog.products.view",
		"operations.notifier.view", "operations.notifier.manage", "operations.archived.view", "operations.advanced-search.view",
		"knowledge.knowledge-base.view", "broadcasts.broadcasts.view", "broadcasts.incidents.view", "broadcasts.incidents.publish",
		"surveys.view", "surveys.responses.view", "surveys.responses.user-data.view", "surveys.responses.export",
		"analytics.overview.view", "analytics.performance.view", "analytics.ratings.view", "analytics.user-data.view", "analytics.export",
	},
	"QC": {
		"dashboard.view", "catalog.users.view", "catalog.agents.view", "catalog.teams.view",
		"operations.notifier.view", "operations.archived.view", "operations.advanced-search.view",
		"analytics.overview.view", "analytics.performance.view", "analytics.ratings.view", "analytics.user-data.view",
		"surveys.responses.view", "surveys.responses.user-data.view",
	},
	"Admin": {
		"dashboard.view",
		"catalog.users.view", "catalog.users.manage", "catalog.agents.view", "catalog.agents.manage", "catalog.teams.view", "catalog.teams.manage",
		"catalog.channels.view", "catalog.channels.manage", "catalog.roles.view", "catalog.roles.manage", "catalog.permissions.view", "catalog.permissions.manage",
		"catalog.products.view", "catalog.products.manage", "operations.notifier.view", "operations.notifier.manage", "operations.archived.view",
		"operations.advanced-search.view", "knowledge.knowledge-base.view", "broadcasts.broadcasts.view", "broadcasts.broadcasts.manage",
		"broadcasts.settings.view", "broadcasts.settings.manage", "broadcasts.incidents.view", "broadcasts.incidents.publish",
		"surveys.view", "surveys.templates.view", "surveys.templates.manage", "surveys.settings.view", "surveys.settings.manage",
		"surveys.campaigns.manage", "surveys.campaigns.send", "surveys.responses.view", "surveys.responses.user-data.view", "surveys.responses.export",
		"analytics.overview.view", "analytics.performance.view", "analytics.ratings.view", "analytics.user-data.view", "analytics.export",
		"analytics.settings.view", "analytics.settings.manage", "analytics.manage", "settings.mattermost.view", "settings.mattermost.manage",
		"settings.realtime-ingestion.view", "settings.realtime-ingestion.manage", "settings.system-health.view", "settings.system-health.recovery.view",
		"settings.system-health.recovery.manage", "settings.system-health.recovery.payload", "settings.integrations.view", "settings.integrations.manage",
		"settings.integrations.credentials.rotate", "settings.integrations.sync", "settings.incident-sources.view", "settings.incident-sources.manage",
		"settings.incident-sources.sync",
	},
}

// ProductSeeds exactly mirrors Laravel ProductSeeder; descriptions are unset there.
var ProductSeeds = productSeeds()

func productSeeds() []ProductSeed {
	raw := []struct {
		name string
		tags []string
	}{
		{"Products-1", []string{"Accounting", "API"}},
		{"Products-2", []string{"Acceleration", "Accounting"}},
	}
	products := make([]ProductSeed, 0, len(raw))
	for productOrder, p := range raw {
		product := ProductSeed{Name: p.name, Slug: slug(p.name), Active: true, Order: productOrder, Tags: make([]TagSeed, 0, len(p.tags))}
		for tagOrder, name := range p.tags {
			product.Tags = append(product.Tags, TagSeed{Name: name, Slug: slug(name), Active: true, Order: tagOrder})
		}
		products = append(products, product)
	}
	return products
}

// slug follows Illuminate\Support\Str::slug for the ASCII ProductSeeder corpus.
func slug(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	dash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func permissionMetadata(permissionSlug string) (domain, resource, action string, err error) {
	parts := strings.Split(permissionSlug, ".")
	if len(parts) < 2 {
		return "", "", "", fmt.Errorf("invalid permission slug %q", permissionSlug)
	}
	domain = parts[0]
	action = parts[len(parts)-1]
	resource = strings.Join(parts[1:len(parts)-1], ".")
	if resource == "" {
		resource = domain
	}
	return domain, resource, action, nil
}

func Seed(ctx context.Context, db *sql.DB, adminEmail, adminPassword string) error {
	for _, p := range permissions {
		domain, resource, action, metadataErr := permissionMetadata(p.Slug)
		if metadataErr != nil {
			return metadataErr
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO permissions(name, slug, description, domain, resource, action, is_system, created_at, updated_at)
			VALUES($1, $2, $3, $4, $5, $6, TRUE, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			ON CONFLICT (slug) DO UPDATE SET
				name = EXCLUDED.name,
				description = EXCLUDED.description,
				domain = EXCLUDED.domain,
				resource = EXCLUDED.resource,
				action = EXCLUDED.action,
				is_system = TRUE,
				updated_at = CURRENT_TIMESTAMP`, p.Name, p.Slug, p.Description, domain, resource, action); err != nil {
			return err
		}
	}
	for _, t := range organizationalTags {
		if _, err := db.ExecContext(ctx, `INSERT INTO tags(name, description, color, created_at, updated_at)
			VALUES($1, $2, $3, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			ON CONFLICT (name) DO UPDATE SET
				description = EXCLUDED.description,
				color = EXCLUDED.color,
				updated_at = CURRENT_TIMESTAMP`, t.Name, t.Description, t.Color); err != nil {
			return err
		}
	}
	for roleName, permissionSlugs := range defaultRolePermissions {
		for _, permissionSlug := range permissionSlugs {
			if _, err := db.ExecContext(ctx, `INSERT INTO permission_tag(permission_id, tag_id, created_at, updated_at)
				SELECT p.id, t.id, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP
				FROM permissions p CROSS JOIN tags t
				WHERE p.slug = $1 AND t.name = $2
				ON CONFLICT (permission_id, tag_id) DO NOTHING`, permissionSlug, roleName); err != nil {
				return err
			}
		}
	}
	for _, p := range ProductSeeds {
		var id int64
		if err := db.QueryRowContext(ctx, `INSERT INTO products(name, slug, description, is_active, sort_order, created_at, updated_at)
			VALUES($1, $2, $3, $4, $5, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
			ON CONFLICT (slug) DO UPDATE SET
				name = EXCLUDED.name,
				description = EXCLUDED.description,
				is_active = EXCLUDED.is_active,
				sort_order = EXCLUDED.sort_order,
				updated_at = CURRENT_TIMESTAMP
			RETURNING id`, p.Name, p.Slug, p.Description, p.Active, p.Order).Scan(&id); err != nil {
			return err
		}
		for _, tag := range p.Tags {
			if _, err := db.ExecContext(ctx, `INSERT INTO product_tags(product_id, name, slug, is_active, sort_order, created_at, updated_at)
				VALUES($1, $2, $3, $4, $5, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
				ON CONFLICT (product_id, slug) DO UPDATE SET
					name = EXCLUDED.name,
					is_active = EXCLUDED.is_active,
					sort_order = EXCLUDED.sort_order,
					updated_at = CURRENT_TIMESTAMP`, id, tag.Name, tag.Slug, tag.Active, tag.Order); err != nil {
				return err
			}
		}
	}
	if adminEmail == "" {
		adminEmail = os.Getenv("BOOTSTRAP_ADMIN_EMAIL")
	}
	if adminPassword == "" {
		adminPassword = os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")
	}
	if strings.TrimSpace(adminEmail) == "" || strings.TrimSpace(adminPassword) == "" {
		return fmt.Errorf("bootstrap admin credentials are required: pass --admin-email and --admin-password or set BOOTSTRAP_ADMIN_EMAIL and BOOTSTRAP_ADMIN_PASSWORD")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(adminPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO agents(name, email, password, is_super_admin, is_bootstrap_admin, status, created_at, updated_at)
		VALUES($1, $2, $3, TRUE, TRUE, 'active', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		ON CONFLICT (email) DO UPDATE SET
			name = EXCLUDED.name,
			password = EXCLUDED.password,
			is_super_admin = TRUE,
			is_bootstrap_admin = TRUE,
			status = 'active',
			updated_at = CURRENT_TIMESTAMP`, "Bootstrap Administrator", adminEmail, string(hash))
	return err
}
