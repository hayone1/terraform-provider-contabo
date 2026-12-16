package contabo

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"testing"

	"contabo.com/openapi"
	"contabo.com/terraform-provider-contabo/client"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

const lbResource = "contabo_load_balancer.lb"

func lbConfig(api *fakeAPI, body string) string {
	return api.providerConfig() + fmt.Sprintf(`
resource "contabo_load_balancer" "lb" {
%s
}
`, body)
}

func checkLBCancelled(api *fakeAPI, want bool) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		api.mu.Lock()
		defer api.mu.Unlock()
		for id, lb := range api.loadBalancers {
			if cancelled := lb["cancelDate"] != nil; cancelled != want {
				return fmt.Errorf("load balancer %s: cancelled = %v, want %v", id, cancelled, want)
			}
		}
		return nil
	}
}

func TestUnitLoadBalancerLifecycle(t *testing.T) {
	api := newFakeAPI(t)

	tlsConfig := lbConfig(api, `
  accept_labs_conditions = true
  name     = "web"
  protocol = "TLS"
  port     = 443
  server {
    ip   = "203.0.113.11"
    port = 443
  }
  server {
    ip   = "203.0.113.10"
    port = 443
  }
`)
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: testProviderFactories(),
		CheckDestroy:      checkLBCancelled(api, true),
		Steps: []resource.TestStep{
			{
				Config: tlsConfig,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(lbResource, "ipv4", "198.51.100.10"),
					resource.TestCheckResourceAttr(lbResource, "status", "active"),
					resource.TestCheckResourceAttr(lbResource, "revision", "1"),
					resource.TestCheckResourceAttr(lbResource, "region", "EU"),
					resource.TestCheckResourceAttr(lbResource, "algorithm", "round_robin"),
					resource.TestCheckResourceAttr(lbResource, "server.#", "2"),
					resource.TestCheckResourceAttrSet(lbResource, "subscription_id"),
					resource.TestCheckResourceAttr(lbResource, "cancel_date", ""),
					func(s *terraform.State) error {
						body := api.lbRequests[0]
						conditions, _ := body["acceptedConditions"].(map[string]interface{})
						if conditions["noSla"] != true || conditions["terms"] != true {
							return fmt.Errorf("the create did not accept the conditions: %v", body)
						}
						if _, ok := body["hostnames"]; ok {
							return fmt.Errorf("an empty hostname list must not be sent: %v", body)
						}
						return nil
					},
				),
			},
			{
				// The API sorts the servers. A set ignores the order, so the
				// same configuration plans no change.
				Config:   tlsConfig,
				PlanOnly: true,
			},
			{
				Config: lbConfig(api, `
  accept_labs_conditions = true
  name      = "web"
  protocol  = "TLS"
  port      = 443
  algorithm = "least_conn"
  hostnames = ["www.example.com", "example.com"]
  server {
    ip   = "203.0.113.10"
    port = 443
  }
  server {
    ip   = "203.0.113.12"
    port = 8443
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(lbResource, "revision", "2"),
					resource.TestCheckResourceAttr(lbResource, "algorithm", "least_conn"),
					resource.TestCheckResourceAttr(lbResource, "hostnames.#", "2"),
					resource.TestCheckResourceAttr(lbResource, "ipv4", "198.51.100.10"),
					func(s *terraform.State) error {
						body := api.lbRequests[len(api.lbRequests)-1]
						if body["revision"] != float64(1) {
							return fmt.Errorf("the update must send the revision 1, sent %v", body["revision"])
						}
						if _, ok := body["acceptedConditions"]; ok {
							return fmt.Errorf("the update must not send acceptedConditions")
						}
						return nil
					},
				),
			},
			{
				// TLS to HTTP without a port: the API chooses port 80.
				Config: lbConfig(api, `
  accept_labs_conditions = true
  name     = "web"
  protocol = "HTTP"
  server {
    ip   = "203.0.113.10"
    port = 80
  }
`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(lbResource, "port", "80"),
					resource.TestCheckResourceAttr(lbResource, "hostnames.#", "0"),
					resource.TestCheckResourceAttr(lbResource, "revision", "3"),
				),
			},
			{
				Config: lbConfig(api, `
  accept_labs_conditions = true
  name                   = "web"
  protocol               = "HTTPS"
  port                   = 443
  hostnames              = ["example.com"]
  redirect_http_to_https = true
  server {
    ip   = "203.0.113.10"
    port = 80
  }
`),
				Check: resource.ComposeTestCheckFunc(
					// An HTTPS load balancer can wait for its DNS records.
					resource.TestCheckResourceAttr(lbResource, "status", "waiting_for_dns"),
					resource.TestCheckResourceAttr(lbResource, "redirect_http_to_https", "true"),
					resource.TestCheckResourceAttr(lbResource, "certificate_state", "pending"),
				),
			},
			{
				ResourceName:            lbResource,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"accept_labs_conditions", "cancel_on_destroy"},
			},
		},
	})
}

func TestUnitLoadBalancerValidation(t *testing.T) {
	api := newFakeAPI(t)
	cases := map[string]struct {
		body string
		err  string
	}{
		"tls without port": {`
  accept_labs_conditions = true
  protocol = "TLS"
`, "the protocol TLS needs a port"},
		"https without hostnames": {`
  accept_labs_conditions = true
  protocol = "HTTPS"
  port     = 443
`, "HTTPS needs at least 1 hostname"},
		"hostnames with tcp": {`
  accept_labs_conditions = true
  protocol  = "TCP"
  port      = 5432
  hostnames = ["db.example.com"]
`, "does not accept hostnames"},
		"redirect with tls": {`
  accept_labs_conditions = true
  protocol               = "TLS"
  port                   = 443
  redirect_http_to_https = true
`, "only possible with the protocol HTTPS"},
		"conditions not accepted": {`
  protocol = "HTTP"
`, "set accept_labs_conditions = true"},
		"wildcard hostname": {`
  accept_labs_conditions = true
  protocol  = "TLS"
  port      = 443
  hostnames = ["*.example.com"]
`, "without a wildcard"},
		"reserved port": {`
  accept_labs_conditions = true
  protocol = "TCP"
  port     = 19001
`, "ports 19000 to 19003"},
		"bad name": {`
  accept_labs_conditions = true
  name     = "web.example"
  protocol = "HTTP"
`, "letters, digits, space, dash or underscore"},
		"unknown algorithm": {`
  accept_labs_conditions = true
  protocol  = "HTTP"
  algorithm = "sticky"
`, "expected algorithm to be one of"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProviderFactories: testProviderFactories(),
				Steps: []resource.TestStep{{
					Config:      lbConfig(api, c.body),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(regexp.QuoteMeta(c.err)),
				}},
			})
		})
	}
	if n := api.callCount("POST /v1/loadbalancers"); n != 0 {
		t.Fatalf("an invalid configuration must not reach the API, got %d creates", n)
	}
}

func TestUnitLoadBalancerLimitReached(t *testing.T) {
	api := newFakeAPI(t)
	api.addLoadBalancer(map[string]interface{}{"name": "other"})
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{{
			Config: lbConfig(api, `
  accept_labs_conditions = true
  protocol = "HTTP"
`),
			ExpectError: regexp.MustCompile(`Import the existing\s+load balancer`),
		}},
	})
}

func TestUnitLoadBalancerServerNotOwned(t *testing.T) {
	api := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{{
			Config: lbConfig(api, `
  accept_labs_conditions = true
  protocol = "HTTP"
  server {
    ip   = "192.0.2.99"
    port = 80
  }
`),
			ExpectError: regexp.MustCompile(`(?s)192\.0\.2\.99 is not an IPv4 address.*main IPv4 address`),
		}},
	})
}

func TestUnitLoadBalancerImportAndKeep(t *testing.T) {
	api := newFakeAPI(t)
	id := api.addLoadBalancer(map[string]interface{}{
		"name": "codejourney", "protocol": "TLS", "port": 443,
		"servers": []interface{}{map[string]interface{}{"ip": "203.0.113.10", "port": float64(443)}},
	})
	config := lbConfig(api, `
  accept_labs_conditions = true
  name              = "codejourney"
  protocol          = "TLS"
  port              = 443
  cancel_on_destroy = false
  server {
    ip   = "203.0.113.10"
    port = 443
  }
`)
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: testProviderFactories(),
		CheckDestroy:      checkLBCancelled(api, false),
		Steps: []resource.TestStep{
			{
				Config:             config,
				ResourceName:       lbResource,
				ImportState:        true,
				ImportStateId:      id,
				ImportStatePersist: true,
			},
			{
				// accept_labs_conditions and cancel_on_destroy only change the
				// state. The update must not send a PUT.
				Config: config,
				Check: func(s *terraform.State) error {
					if n := api.callCount("PUT /v1/loadbalancers/"); n != 0 {
						return fmt.Errorf("expected no PUT, got %d", n)
					}
					return nil
				},
			},
		},
	})
	if n := api.callCount("POST /v1/subscriptions/cancel/"); n != 0 {
		t.Fatalf("cancel_on_destroy = false must not cancel, got %d cancels", n)
	}
}

func TestUnitLoadBalancerRemovedOutside(t *testing.T) {
	api := newFakeAPI(t)
	config := lbConfig(api, `
  accept_labs_conditions = true
  protocol = "HTTP"
`)
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					api.mu.Lock()
					defer api.mu.Unlock()
					for id := range api.loadBalancers {
						delete(api.loadBalancers, id)
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestUnitLoadBalancerConflictHint(t *testing.T) {
	api := newFakeAPI(t)
	id := api.addLoadBalancer(map[string]interface{}{"revision": 5})
	_, httpResp, err := updateLoadBalancer(context.Background(), testClient(t, api), id, loadBalancerConfig{Protocol: "TCP", Port: 5432, Servers: []loadBalancerServer{}, Revision: 4})
	if err == nil {
		t.Fatal("expected a conflict")
	}
	diags := loadBalancerDiags(httpResp, err)
	if !regexp.MustCompile(`Someone changed the load balancer`).MatchString(diags[0].Detail) {
		t.Fatalf("missing hint: %s", diags[0].Detail)
	}
}

func TestUnitLoadBalancerDataSource(t *testing.T) {
	api := newFakeAPI(t)
	id := api.addLoadBalancer(map[string]interface{}{
		"name": "codejourney", "protocol": "TLS", "port": 443, "hostnames": []interface{}{"example.com"},
		"servers": []interface{}{map[string]interface{}{"ip": "203.0.113.10", "port": float64(443)}},
	})
	api.addLoadBalancer(map[string]interface{}{"name": "codejourney-2", "region": "US"})
	resource.UnitTest(t, resource.TestCase{
		ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: api.providerConfig() + fmt.Sprintf(`
data "contabo_load_balancer" "by_name" {
  name = "codejourney"
}
data "contabo_load_balancer" "by_id" {
  id = %q
}
`, id),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.contabo_load_balancer.by_name", "id", id),
					resource.TestCheckResourceAttr("data.contabo_load_balancer.by_name", "ipv4", "198.51.100.7"),
					resource.TestCheckResourceAttr("data.contabo_load_balancer.by_name", "servers.0.ip", "203.0.113.10"),
					resource.TestCheckResourceAttrSet("data.contabo_load_balancer.by_name", "subscription_id"),
					resource.TestCheckResourceAttr("data.contabo_load_balancer.by_id", "name", "codejourney"),
					resource.TestCheckResourceAttr("data.contabo_load_balancer.by_id", "hostnames.#", "1"),
				),
			},
			{
				Config: api.providerConfig() + `
data "contabo_load_balancer" "missing" {
  name = "nothing"
}
`,
				ExpectError: regexp.MustCompile(`no load balancer has the name "nothing"`),
			},
		},
	})
}

type bearerTransport struct{}

func (bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer test")
	return http.DefaultTransport.RoundTrip(r)
}

// testClient returns an API client for direct calls against the fake.
func testClient(t *testing.T, api *fakeAPI) *openapi.APIClient {
	t.Helper()
	return client.NewClientWithHTTPClient(api.server.URL, &http.Client{Transport: bearerTransport{}})
}
