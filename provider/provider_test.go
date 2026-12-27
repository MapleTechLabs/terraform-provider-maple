package provider

import (
	"fmt"
	"github.com/MapleTechLabs/terraform-provider-maple/fakeapi"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var factories = map[string]func() (tfprotov6.ProviderServer, error){
	"maple": providerserver.NewProtocol6WithError(New("test")()),
}

func providerBlock(api *fakeapi.API) string {
	return fmt.Sprintf(`
provider "maple" {
  api_url = %q
  api_key = %q
}
`, api.URL(), fakeapi.Key)
}

func TestDashboardLifecycle(t *testing.T) {
	api := fakeapi.New(t)
	widgets := `widgets = jsonencode([
    { id = "w1", visualization = "chart", layout = { x = 0, y = 0, w = 6, h = 4 } },
  ])`
	configWith := func(name, description, widgets string) string {
		desc := ""
		if description != "" {
			desc = fmt.Sprintf("description = %q", description)
		}
		return providerBlock(api) + fmt.Sprintf(`
resource "maple_dashboard" "ops" {
  name = %q
  %s
  tags = ["production"]
  %s
}
`, name, desc, widgets)
	}
	config := func(name, description string) string { return configWith(name, description, widgets) }
	var firstID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: config("Operations", "Golden signals"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr("maple_dashboard.ops", "id", regexp.MustCompile(`^dash_`)),
					// The API's default, unset in config, is read back.
					resource.TestCheckResourceAttr("maple_dashboard.ops", "time_range", `{"type":"relative","value":"12h"}`),
					captureID("maple_dashboard.ops", &firstID),
				),
			},
			{
				// Removing the description clears it with an explicit null.
				Config: config("Operations v2", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("maple_dashboard.ops", "name", "Operations v2"),
					resource.TestCheckNoResourceAttr("maple_dashboard.ops", "description"),
					func(*terraform.State) error {
						body := api.LastBody("PATCH", "/v2/dashboards/")
						if v, ok := body["description"]; !ok || v != nil {
							return fmt.Errorf("PATCH body should clear description, got %v", body)
						}
						return nil
					},
					sameID("maple_dashboard.ops", &firstID),
				),
			},
			{
				// A widget edited in the UI shows up as drift and is put back.
				PreConfig: func() {
					api.Mutate("/v2/dashboards/"+firstID, func(obj map[string]any) {
						obj["widgets"] = []any{map[string]any{"id": "w1", "visualization": "table"}}
					})
				},
				Config: config("Operations v2", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("maple_dashboard.ops", plancheck.ResourceActionUpdate)},
				},
			},
			{
				// Removing widgets empties the list with [], which the API accepts.
				Config: configWith("Operations v2", "", ""),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("maple_dashboard.ops", "widgets"),
					func(*terraform.State) error {
						body := api.LastBody("PATCH", "/v2/dashboards/")
						if w, ok := body["widgets"].([]any); !ok || len(w) != 0 {
							return fmt.Errorf("PATCH should send widgets = [], got %v", body)
						}
						return nil
					},
				),
			},
			{
				ResourceName: "maple_dashboard.ops",
				ImportState:  true,
				// jsonencode output and the imported canonical JSON are byte-identical.
				ImportStateVerify: true,
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if api.Count("DELETE", "/v2/dashboards/") != 1 {
				return fmt.Errorf("expected one DELETE")
			}
			return nil
		},
	})
}

func TestAlertRuleWithDestination(t *testing.T) {
	api := fakeapi.New(t)
	config := func(notes string) string {
		n := ""
		if notes != "" {
			n = fmt.Sprintf("notes = %q", notes)
		}
		return providerBlock(api) + fmt.Sprintf(`
resource "maple_alert_destination" "oncall" {
  type           = "webhook"
  name           = "On-call"
  url            = "https://hooks.example.com/maple"
  signing_secret = "s3cret"
}

resource "maple_alert_rule" "errors" {
  name            = "Checkout error rate"
  severity        = "critical"
  signal_type     = "error_rate"
  comparator      = "gt"
  threshold       = 0.05
  window_minutes  = 5
  service_names   = ["checkout"]
  tags            = ["checkout", "tier-1"]
  destination_ids = [maple_alert_destination.oncall.id]
  %s
}
`, n)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: config("Page the checkout team"),

				Check: resource.ComposeTestCheckFunc(
					// Write-only: kept from config though the API never echoes it.
					resource.TestCheckResourceAttr("maple_alert_destination.oncall", "url", "https://hooks.example.com/maple"),
					resource.TestCheckResourceAttr("maple_alert_destination.oncall", "enabled", "true"),
					resource.TestCheckResourceAttrPair("maple_alert_rule.errors", "destination_ids.0", "maple_alert_destination.oncall", "id"),
					resource.TestCheckResourceAttr("maple_alert_rule.errors", "consecutive_breaches_required", "2"),
					resource.TestCheckResourceAttr("maple_alert_rule.errors", "thresholds", `[{"destination_ids":["dest_1"],"recovery_value":null,"severity":"critical","upper":null,"value":0.05}]`),
					func(*terraform.State) error {
						body := api.LastBody("POST", "/v2/alerts/destinations")
						if body["signing_secret"] != "s3cret" || body["url"] != "https://hooks.example.com/maple" {
							return fmt.Errorf("destination create body missing channel fields: %v", body)
						}
						return nil
					},
				),
			},
			{
				Config: config(""),
				Check: func(*terraform.State) error {
					body := api.LastBody("PATCH", "/v2/alerts/rules/")
					if v, ok := body["notes"]; !ok || v != nil {
						return fmt.Errorf("PATCH should clear notes, got %v", body)
					}
					return nil
				},
			},
			{
				ResourceName:      "maple_alert_rule.errors",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAlertRuleRejectsUppercaseTags(t *testing.T) {
	api := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: providerBlock(api) + `
resource "maple_alert_rule" "r" {
  name           = "r"
  signal_type    = "throughput"
  comparator     = "lt"
  window_minutes = 5
  tags           = ["Checkout"]
}
`,
			ExpectError: regexp.MustCompile(`Tag must be lowercase`),
		}},
	})
}

func TestApiKeyRotateAndRevoke(t *testing.T) {
	api := fakeapi.New(t)
	config := func(rotate string) string {
		return providerBlock(api) + fmt.Sprintf(`
resource "maple_api_key" "ci" {
  name   = "ci"
  scopes = ["dashboards:read"]
  rotate = %q
}
`, rotate)
	}
	var firstID, firstSecret, rolledID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: config("2026-10"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr("maple_api_key.ci", "secret", regexp.MustCompile(`^maple_ak_new`)),
					resource.TestCheckResourceAttr("maple_api_key.ci", "kind", "standard"),
					captureID("maple_api_key.ci", &firstID),
					captureAttr("maple_api_key.ci", "secret", &firstSecret),
				),
			},
			{
				// Changing the keeper rolls the key (an update, not destroy + create):
				// the old key is revoked and its replacement has a new ID.
				Config: config("2026-11"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("maple_api_key.ci", plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr("maple_api_key.ci", "secret", regexp.MustCompile(`^maple_ak_rolled`)),
					captureID("maple_api_key.ci", &rolledID),
					func(*terraform.State) error {
						if rolledID == firstID {
							return fmt.Errorf("rolled key kept ID %s", firstID)
						}
						return nil
					},
				),
			},
			{
				// A key revoked outside Terraform is created again.
				PreConfig: func() {
					api.Mutate("/v2/api_keys/"+rolledID, func(obj map[string]any) { obj["revoked"] = true })
				},
				Config: config("2026-11"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("maple_api_key.ci", plancheck.ResourceActionCreate)},
				},
			},
		},
	})
	if api.Count("POST", "/v2/api_keys/"+firstID+"/roll") != 1 {
		t.Fatalf("expected exactly one roll of %s", firstID)
	}
}

func TestUptimeMonitorTypeChangeReplaces(t *testing.T) {
	api := fakeapi.New(t)
	httpConfig := providerBlock(api) + `
resource "maple_uptime_monitor" "site" {
  name = "Website"
  config = jsonencode({
    type       = "http"
    url        = "https://example.com/health"
    assertions = [{ type = "status", op = "is", value = "2xx" }]
  })
  interval_seconds = 60
}
`
	heartbeatConfig := providerBlock(api) + `
resource "maple_uptime_monitor" "site" {
  name = "Website"
  config = jsonencode({
    type          = "heartbeat"
    schedule      = { type = "interval", seconds = 300 }
    grace_seconds = 60
  })
}
`
	var firstID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				// The API adds method = "GET"; that is not drift.
				Config: httpConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("maple_uptime_monitor.site", "kind", "http"),
					captureID("maple_uptime_monitor.site", &firstID),
					func(*terraform.State) error {
						if kind := api.LastBody("POST", "/v2/uptime_monitors")["kind"]; kind != "http" {
							return fmt.Errorf("create body kind = %v, want http", kind)
						}
						return nil
					},
				),
			},
			{
				Config: heartbeatConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("maple_uptime_monitor.site", plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("maple_uptime_monitor.site", "kind", "heartbeat"),
					resource.TestMatchResourceAttr("maple_uptime_monitor.site", "heartbeat_url", regexp.MustCompile(`/hb/upm_`)),
				),
			},
		},
	})
}

func TestScrapeTargetCredentialsAreWriteOnly(t *testing.T) {
	api := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: providerBlock(api) + `
resource "maple_scrape_target" "node" {
  name             = "node-exporter"
  url              = "https://metrics.example.com/metrics"
  auth_type        = "bearer"
  auth_credentials = "token-123"
}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("maple_scrape_target.node", "auth_credentials", "token-123"),
					resource.TestCheckResourceAttr("maple_scrape_target.node", "target_type", "prometheus"),
					resource.TestCheckResourceAttr("maple_scrape_target.node", "scrape_interval_seconds", "15"),
				),
			},
			{
				ResourceName:            "maple_scrape_target.node",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"auth_credentials"},
			},
		},
	})
}

func TestPagingResources(t *testing.T) {
	api := fakeapi.New(t)
	config := func(alerting, windows string) string {
		return providerBlock(api) + fmt.Sprintf(`
resource "maple_alert_destination" "incident_io" {
  type                   = "incident-io"
  name                   = "incident.io"
  alert_source_config_id = "01ABC"
  token                  = "t0ken"
}

resource "maple_oncall_schedule" "checkout" {
  name      = "Checkout"
  time_zone = "Europe/Berlin"
  layers = jsonencode([{
    name         = "Primary"
    participants = ["user_1"]
    rotation     = { kind = "weekly", handoff_weekday = "mon", handoff_time = "09:00" }
    # The API returns this as 2027-01-04T08:00:00.000Z; that is not drift.
    starts_at    = "2027-01-04T09:00:00+01:00"
  }])
}

resource "maple_escalation_chain" "checkout" {
  name = "Checkout"
  steps = jsonencode([{
    targets      = [{ type = "schedule", schedule_id = maple_oncall_schedule.checkout.id }]
    wait_minutes = 10
  }])
}

resource "maple_maintenance_window" "db" {
  name     = "Database"
  matchers = jsonencode({ services = ["postgres"] })
  schedule = jsonencode(%s)
}

resource "maple_slo" "checkout" {
  name           = "Checkout availability"
  service_name   = "checkout"
  sli            = jsonencode({ type = "availability" })
  target_percent = 99.9
  alerting       = jsonencode({ %s })
}
`, windows, alerting)
	}
	once := `{ type = "once", starts_at = "2027-02-01T00:00:00Z", ends_at = "2027-02-01T02:00:00Z" }`
	weekly := `{ type = "weekly", time_zone = "Europe/Berlin", days = ["sat"], start_time = "02:00", duration_minutes = 90 }`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: config(`critical_destination_ids = [maple_alert_destination.incident_io.id]`, once),
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr("maple_slo.checkout", "id", regexp.MustCompile(`^slo_`)),
					resource.TestCheckResourceAttr("maple_slo.checkout", "window_days", "30"),
					resource.TestCheckResourceAttr("maple_escalation_chain.checkout", "repeat_count", "0"),
					resource.TestCheckResourceAttr("maple_alert_destination.incident_io", "token", "t0ken"),
				),
			},
			{
				// The API keeps a destination list that is left out, so dropping one sends [].
				Config: config(`enabled = false`, weekly),
				Check: func(*terraform.State) error {
					alerting, _ := api.LastBody("PATCH", "/v2/slos/")["alerting"].(map[string]any)
					if ids, ok := alerting["critical_destination_ids"].([]any); !ok || len(ids) != 0 {
						return fmt.Errorf("PATCH should clear critical_destination_ids, got %v", alerting)
					}
					return nil
				},
			},
			{ResourceName: "maple_escalation_chain.checkout", ImportState: true, ImportStateVerify: true},
			{ResourceName: "maple_maintenance_window.db", ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestIngestResources(t *testing.T) {
	api := fakeapi.New(t)
	config := func(source string) string {
		return providerBlock(api) + fmt.Sprintf(`
resource "maple_ingest_rule" "debug" {
  name       = "Drop debug logs"
  signals    = ["logs"]
  conditions = jsonencode([{ field = "severity", op = "lt", value = "info" }])
  action     = jsonencode({ type = "drop", keep_percent = 0 })
}

resource "maple_attribute_mapping" "tenant" {
  name           = "Tenant"
  source_context = "span"
  source_key     = "tenant"
  target_key     = "tenant.id"
  operation      = "move"
}

resource "maple_source" "checkout" {
  name     = "Checkout"
  platform = "nodejs"
  %s
}
`, source)
	}
	var secret string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: config(`
  allowed_signals     = ["traces"]
  expires_at          = "2027-06-01T00:00:00Z"
  resource_attributes = jsonencode([{ key = "team", value = "checkout", mode = "set" }])`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("maple_source.checkout", "expires_at", "2027-06-01T00:00:00Z"),
					resource.TestMatchResourceAttr("maple_source.checkout", "secret", regexp.MustCompile(`^maple_src_`)),
					captureAttr("maple_source.checkout", "secret", &secret),
				),
			},
			{
				// The token is only returned once, so an update keeps it; signals clear with null.
				Config: config(""),
				Check: func(s *terraform.State) error {
					body := api.LastBody("PATCH", "/v2/sources/")
					if signals, ok := body["allowed_signals"]; !ok || signals != nil {
						return fmt.Errorf("PATCH should send allowed_signals = null, got %v", body)
					}
					return resource.TestCheckResourceAttr("maple_source.checkout", "secret", secret)(s)
				},
			},
			{ResourceName: "maple_ingest_rule.debug", ImportState: true, ImportStateVerify: true},
			{ResourceName: "maple_attribute_mapping.tenant", ImportState: true, ImportStateVerify: true},
			{ResourceName: "maple_source.checkout", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"secret"}},
		},
	})
}

func TestIngestKeysDataSource(t *testing.T) {
	api := fakeapi.New(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: providerBlock(api) + `data "maple_ingest_keys" "this" {}`,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("data.maple_ingest_keys.this", "private_key", "maple_sk_test"),
				resource.TestCheckResourceAttr("data.maple_ingest_keys.this", "public_rotated_at", "2026-10-01T00:00:00Z"),
			),
		}},
	})
}

// Terraform identifies as itself; a host embedding the provider names its own product.
func TestUserAgent(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts []Option
		want string
	}{
		{"terraform", nil, "terraform-provider-maple/1.2.3"},
		{"embedded", []Option{WithUserAgent("pulumi-maple")}, "pulumi-maple/1.2.3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := fakeapi.New(t)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
					"maple": providerserver.NewProtocol6WithError(New("1.2.3", tc.opts...)()),
				},
				Steps: []resource.TestStep{{Config: providerBlock(api) + `data "maple_ingest_keys" "this" {}`}},
			})
			if got := api.UserAgents(); len(got) != 1 || got[0] != tc.want {
				t.Fatalf("User-Agent %q, want [%q]", got, tc.want)
			}
		})
	}
}

func TestMissingAPIKey(t *testing.T) {
	t.Setenv("MAPLE_API_KEY", "")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config:      `data "maple_ingest_keys" "this" {}`,
			ExpectError: regexp.MustCompile(`Missing Maple API key`),
		}},
	})
}

func captureID(name string, into *string) resource.TestCheckFunc {
	return captureAttr(name, "id", into)
}

func captureAttr(name, attr string, into *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("%s not in state", name)
		}
		*into = rs.Primary.Attributes[attr]
		return nil
	}
}

func sameID(name string, want *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if got := s.RootModule().Resources[name].Primary.ID; got != *want {
			return fmt.Errorf("%s id changed from %s to %s", name, *want, got)
		}
		return nil
	}
}

// Hosts that cannot change an ID on update (Pulumi) replace the key instead of
// rolling it: a new key is created and the old one revoked, never rolled.
func TestApiKeyRotateReplacesWithOption(t *testing.T) {
	api := fakeapi.New(t)
	config := func(rotate string) string {
		return providerBlock(api) + fmt.Sprintf(`
resource "maple_api_key" "ci" {
  name   = "ci"
  rotate = %q
}
`, rotate)
	}
	var firstID, secondID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: map[string]func() (tfprotov6.ProviderServer, error){
			"maple": providerserver.NewProtocol6WithError(New("test", WithRotateReplaces())()),
		},
		Steps: []resource.TestStep{
			{
				Config: config("2026-10"),
				Check:  captureID("maple_api_key.ci", &firstID),
			},
			{
				Config: config("2026-11"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("maple_api_key.ci", plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestMatchResourceAttr("maple_api_key.ci", "secret", regexp.MustCompile(`^maple_ak_new`)),
					captureID("maple_api_key.ci", &secondID),
				),
			},
		},
	})
	if secondID == firstID {
		t.Fatalf("replacement kept ID %s", firstID)
	}
	if n := api.Count("POST", "/v2/api_keys/"+firstID+"/roll"); n != 0 {
		t.Fatalf("rolled %d times, want a replace", n)
	}
	if n := api.Count("DELETE", "/v2/api_keys/"+firstID); n != 1 {
		t.Fatalf("old key revoked %d times, want 1", n)
	}
}
