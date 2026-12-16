package contabo

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"time"

	"contabo.com/openapi"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

// loadBalancerLabsNotice is the first paragraph of every load balancer
// description. The load balancer is a Labs product, and users must know that
// before they depend on it.
const loadBalancerLabsNotice = "**This feature is not stable.** The Contabo load balancer is part of Contabo Labs. Labs products are tests: Contabo can change the load balancer or its API at any time, and Contabo gives no service level agreement (SLA). A change of the API can stop this resource from working until a new version of the provider is released. Do not use the load balancer for traffic that must not stop."

const loadBalancerLimitsNotice = "During the Labs phase, these limits apply: you can have only 1 load balancer in each location, a load balancer can have at most 10 servers and at most 16 hostnames, the only location is `EU` (Lauterbourg, Hub Europe), and the load balancer is free of charge. The load balancer has 1 listener: 1 protocol on 1 port. The load balancer only checks the servers passively: when a server fails 5 times in a row, the load balancer pauses the server for about 30 seconds. A server that does not answer at all still gets requests, and these requests fail. Add only servers that serve the port."

func resourceLoadBalancer() *schema.Resource {
	return &schema.Resource{
		Description: loadBalancerLabsNotice + "\n\n" +
			"This resource manages a load balancer. The load balancer gets its own public IPv4 address and sends the traffic of 1 port to your servers. The servers must be instances or dedicated servers of your account, and the load balancer uses their main IPv4 address.\n\n" +
			loadBalancerLimitsNotice + "\n\n" +
			"The protocol decides what the load balancer does with the traffic:\n\n" +
			"- `HTTP`: The load balancer sends HTTP requests to the servers. The default port is 80.\n" +
			"- `HTTPS`: The load balancer ends TLS with a certificate that Contabo gets for the `hostnames`, and sends the requests to the servers. Contabo can only get the certificate after the DNS records of every hostname point to the address of the load balancer. Until then, the status is `waiting_for_dns`. With `redirect_http_to_https = true`, the load balancer also answers on port 80 and sends every request to HTTPS.\n" +
			"- `TCP`: The load balancer sends TCP connections to the servers.\n" +
			"- `TLS`: The load balancer sends TLS connections to the servers without ending TLS (TLS passthrough). The servers need their own certificates. With `hostnames`, the load balancer only accepts connections for these names.\n\n" +
			"The connections to the servers do not come from the public IPv4 address of the load balancer. They come from other addresses of Contabo (in December 2026, for example from `84.39.150.2`). Keep this in mind for firewall rules. With `TCP` and `TLS`, the servers do not see the address of the client. With `HTTP` and `HTTPS`, the load balancer adds the address of the client to the `X-Forwarded-For` header. With `HTTPS`, the load balancer sends plain HTTP to the servers. During the Labs phase, the load balancer does not support the PROXY protocol, sticky sessions, UDP, IPv6 or health checks that you configure.\n\n" +
			"**Destroy:** Contabo has no API call that deletes a load balancer at once. When Terraform destroys this resource, the provider cancels the load balancer. Contabo keeps a cancelled load balancer until the end of the contract period, which is about 1 month. Until that date, the load balancer still works, and you cannot create another load balancer in the same location. To use the load balancer again, revoke the cancellation in the Customer Control Panel and import the load balancer. If destroying the resource must not cancel the load balancer, set `cancel_on_destroy = false`. A change of `region` replaces the load balancer, so the same limit applies.",
		CreateContext: resourceLoadBalancerCreate,
		ReadContext:   resourceLoadBalancerRead,
		UpdateContext: resourceLoadBalancerUpdate,
		DeleteContext: resourceLoadBalancerDelete,
		CustomizeDiff: resourceLoadBalancerCustomizeDiff,
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		Timeouts: &schema.ResourceTimeout{
			Create: schema.DefaultTimeout(15 * time.Minute),
			Update: schema.DefaultTimeout(15 * time.Minute),
		},
		Schema: resourceLoadBalancerSchema(),
	}
}

func resourceLoadBalancerSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"accept_labs_conditions": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     false,
			Description: "Set this value to `true` to accept the conditions of the Labs phase: the notice that Contabo gives no SLA for the load balancer, and the general terms of Contabo. The API does not create a load balancer without this acceptance. The value only matters when the provider creates a load balancer.",
		},
		"name": {
			Type:     schema.TypeString,
			Optional: true,
			Computed: true,
			ValidateFunc: func(value interface{}, key string) ([]string, []error) {
				if !validLoadBalancerName(value.(string)) {
					return nil, []error{fmt.Errorf("%s must have 1 to 64 characters: letters, digits, space, dash or underscore", key)}
				}
				return nil, nil
			},
			Description: "The name of the load balancer. The name has 1 to 64 characters: letters, digits, spaces, dashes and underscores. If you do not set a name, Contabo sets a name.",
		},
		"region": {
			Type:        schema.TypeString,
			Optional:    true,
			ForceNew:    true,
			Default:     "EU",
			Description: "The location of the load balancer. During the Labs phase, the only location is `EU`. The default value is `EU`. A change of this value replaces the load balancer (see the destroy note above).",
		},
		"protocol": {
			Type:         schema.TypeString,
			Required:     true,
			ValidateFunc: validation.StringInSlice(loadBalancerProtocols, false),
			Description:  "The protocol of the listener: `HTTP`, `HTTPS`, `TCP` or `TLS`.",
		},
		"port": {
			Type:     schema.TypeInt,
			Optional: true,
			Computed: true,
			ValidateFunc: func(value interface{}, key string) ([]string, []error) {
				port := value.(int)
				if port < 1 || port > 65535 {
					return nil, []error{fmt.Errorf("%s must be between 1 and 65535", key)}
				}
				if isReservedLoadBalancerPort(port) {
					return nil, []error{fmt.Errorf("%s cannot be %d: the load balancer uses the ports 19000 to 19003 itself", key, port)}
				}
				return nil, nil
			},
			Description: "The port on which the load balancer listens. The protocols `HTTPS`, `TCP` and `TLS` need a port. For `HTTP`, the default port is 80. The ports 19000 to 19003 are not available.",
		},
		"algorithm": {
			Type:         schema.TypeString,
			Optional:     true,
			Default:      "round_robin",
			ValidateFunc: validation.StringInSlice(loadBalancerAlgorithms, false),
			Description:  "How the load balancer selects a server: `round_robin` sends each new connection to the next server, and `least_conn` sends each new connection to the server with the fewest open connections. The default value is `round_robin`.",
		},
		"hostnames": {
			Type:     schema.TypeSet,
			Optional: true,
			MaxItems: loadBalancerMaxHostnames,
			Elem: &schema.Schema{
				Type: schema.TypeString,
				ValidateFunc: func(value interface{}, key string) ([]string, []error) {
					if !validLoadBalancerHostname(value.(string)) {
						return nil, []error{fmt.Errorf("%s must be a lowercase DNS name without a wildcard, for example www.example.com", key)}
					}
					return nil, nil
				},
			},
			Description: "The hostnames of the load balancer, at most 16. A hostname is a lowercase DNS name without a wildcard. `HTTPS` needs at least 1 hostname, and Contabo gets a certificate for every hostname. `TLS` accepts hostnames, and then only accepts connections for these names. `HTTP` and `TCP` do not accept hostnames.",
		},
		"redirect_http_to_https": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     false,
			Description: "Only for `HTTPS`. When the value is `true`, the load balancer also listens on port 80 and redirects every request to HTTPS with the status code 308. The default value is `false`.",
		},
		"server": {
			Type:     schema.TypeSet,
			Optional: true,
			MaxItems: loadBalancerMaxServers,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"ip": {
						Type:         schema.TypeString,
						Required:     true,
						ValidateFunc: validation.IsIPv4Address,
						Description:  "The main IPv4 address of an instance or a dedicated server of your account.",
					},
					"port": {
						Type:         schema.TypeInt,
						Required:     true,
						ValidateFunc: validation.IntBetween(1, 65535),
						Description:  "The port of the server that gets the traffic.",
					},
				},
			},
			Description: "A server that gets the traffic of the load balancer, at most 10 servers. The same server can appear more than once with different ports. A load balancer without servers answers HTTP and HTTPS requests with the status code 500, and closes TCP and TLS connections. When a server gets a new main IPv4 address, Contabo changes the address in the load balancer. When you cancel or move a server, Contabo removes the server from the load balancer.",
		},
		"cancel_on_destroy": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     true,
			Description: "Whether destroying the resource cancels the load balancer. When the value is `false`, destroying the resource only removes the load balancer from the Terraform state, and the load balancer keeps running. The default value is `true`.",
		},
		"ipv4": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The public IPv4 address of the load balancer. The address does not change while the load balancer exists. Point your DNS records to this address.",
		},
		"status": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The status of the load balancer: `pending` while Contabo applies a change, `waiting_for_dns` while an `HTTPS` load balancer waits for its DNS records, `active`, or `suspended`.",
		},
		"revision": {
			Type:        schema.TypeInt,
			Computed:    true,
			Description: "The revision of the configuration. Every change increases the revision. The provider sends the revision with every update, so that the provider does not overwrite a change that someone else made in the meantime.",
		},
		"created_at": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The time when the load balancer was created.",
		},
		"subscription_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The id of the subscription of the load balancer. The provider cancels this subscription when Terraform destroys the resource.",
		},
		"cancel_date": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The date on which Contabo stops the load balancer, when the load balancer is cancelled. The value is empty when the load balancer is not cancelled.",
		},
		"tenant_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The tenant of the account.",
		},
		"customer_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The customer number of the account.",
		},
		"certificate_state": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "Only for `HTTPS`: the state of the certificate that Contabo gets for the hostnames, when the API reports one. The value is empty for the other protocols, and the API does not always report the state. The `status` attribute is the better signal: `waiting_for_dns` means that Contabo cannot get the certificate yet.",
		},
	}
}

func resourceLoadBalancerCustomizeDiff(ctx context.Context, d *schema.ResourceDiff, m interface{}) error {
	protocol := d.Get("protocol").(string)
	if protocol == "" {
		// Unknown until apply.
		return nil
	}
	portRaw := d.GetRawConfig().GetAttr("port")
	portUnset := portRaw.IsKnown() && portRaw.IsNull()
	if portUnset && (d.Id() == "" || d.HasChange("protocol")) {
		if loadBalancerProtocolNeedsPort(protocol) {
			return fmt.Errorf("the protocol %s needs a port", protocol)
		}
		// HTTP without a port: the API chooses the port (80).
		if d.Id() != "" {
			if err := d.SetNewComputed("port"); err != nil {
				return err
			}
		}
	}
	if d.NewValueKnown("hostnames") {
		hostnames := d.Get("hostnames").(*schema.Set).Len()
		if protocol == "HTTPS" && hostnames == 0 {
			return fmt.Errorf("the protocol HTTPS needs at least 1 hostname, because Contabo gets a certificate for the hostnames")
		}
		if hostnames > 0 && !loadBalancerProtocolAllowsHostnames(protocol) {
			return fmt.Errorf("the protocol %s does not accept hostnames; only HTTPS and TLS do", protocol)
		}
	}
	if d.Get("redirect_http_to_https").(bool) && protocol != "HTTPS" {
		return fmt.Errorf("redirect_http_to_https is only possible with the protocol HTTPS")
	}
	if d.Id() == "" && d.NewValueKnown("accept_labs_conditions") && !d.Get("accept_labs_conditions").(bool) {
		return fmt.Errorf("set accept_labs_conditions = true to create a load balancer: Contabo only creates a Labs load balancer when you accept that there is no SLA and accept the general terms")
	}
	return nil
}

// loadBalancerConfigFromResource builds the request body from the
// configuration. The API replaces the whole configuration with every update.
func loadBalancerConfigFromResource(d *schema.ResourceData) loadBalancerConfig {
	protocol := d.Get("protocol").(string)
	config := loadBalancerConfig{
		Protocol:  protocol,
		Algorithm: d.Get("algorithm").(string),
		Servers:   expandLoadBalancerServers(d.Get("server").(*schema.Set)),
	}
	// "name" and "port" are Computed: the configured value, or the value
	// that the API chose before.
	if name, ok := d.GetOk("name"); ok {
		config.Name = name.(string)
	}
	if port, ok := d.GetOk("port"); ok {
		config.Port = port.(int)
	}
	// After a change from another protocol to HTTP, the old port stays in
	// the state. Only send it when the configuration sets it.
	if protocol == "HTTP" {
		if raw := d.GetRawConfig(); !raw.IsNull() {
			if port := raw.GetAttr("port"); port.IsKnown() && port.IsNull() {
				config.Port = 0
			}
		}
	}
	if loadBalancerProtocolAllowsHostnames(protocol) {
		hostnames := stringSetToSlice(d.Get("hostnames").(*schema.Set))
		sort.Strings(hostnames)
		config.Hostnames = hostnames
	}
	if protocol == "HTTPS" {
		redirect := d.Get("redirect_http_to_https").(bool)
		config.RedirectHttpToHttps = &redirect
	}
	return config
}

func expandLoadBalancerServers(set *schema.Set) []loadBalancerServer {
	servers := []loadBalancerServer{}
	if set == nil {
		return servers
	}
	for _, item := range set.List() {
		server := item.(map[string]interface{})
		servers = append(servers, loadBalancerServer{Ip: server["ip"].(string), Port: server["port"].(int)})
	}
	sort.Slice(servers, func(i, j int) bool {
		if servers[i].Ip != servers[j].Ip {
			return servers[i].Ip < servers[j].Ip
		}
		return servers[i].Port < servers[j].Port
	})
	return servers
}

func flattenLoadBalancerServers(servers []loadBalancerServer) []interface{} {
	out := make([]interface{}, 0, len(servers))
	for _, server := range servers {
		out = append(out, map[string]interface{}{"ip": server.Ip, "port": server.Port})
	}
	return out
}

func loadBalancerValues(lb *loadBalancerResponse) map[string]interface{} {
	hostnames := lb.Hostnames
	if hostnames == nil {
		hostnames = []string{}
	}
	certificateState := ""
	if lb.Certificate != nil {
		certificateState = lb.Certificate.State
	}
	return map[string]interface{}{
		"id":                     lb.Id,
		"name":                   lb.Name,
		"region":                 lb.Region,
		"protocol":               lb.Protocol,
		"port":                   lb.Port,
		"algorithm":              lb.Algorithm,
		"hostnames":              hostnames,
		"redirect_http_to_https": lb.redirect(),
		"server":                 flattenLoadBalancerServers(lb.Servers),
		"servers":                flattenLoadBalancerServers(lb.Servers),
		"ipv4":                   lb.Ipv4,
		"status":                 lb.Status,
		"revision":               lb.Revision,
		"created_at":             lb.CreatedAt,
		"subscription_id":        lb.SubscriptionId,
		"cancel_date":            lb.cancelDate(),
		"tenant_id":              lb.TenantId,
		"customer_id":            lb.CustomerId,
		"certificate_state":      certificateState,
	}
}

// loadBalancerDiags explains the error codes of the load balancer API that a
// user can act on.
func loadBalancerDiags(httpResp *http.Response, err error) diag.Diagnostics {
	diags := apiErrorDiags(httpResp, err)
	apiErr := loadBalancerErrorCode(httpResp)
	hint := ""
	switch apiErr.Code {
	case "LB_LIMIT_REACHED":
		hint = "During the Labs phase, Contabo allows only 1 load balancer in each location, also a cancelled load balancer until its cancel date. Import the existing load balancer with \"terraform import\" instead (\"contabo_load_balancer\" data source or the Customer Control Panel show its id). If the existing load balancer is cancelled, revoke the cancellation in the Customer Control Panel first."
	case "LB_CHANGED_BY_OTHERS":
		hint = "Someone changed the load balancer after Terraform read it. Run \"terraform plan\" again to see the current configuration, then apply again."
	case "LB_SERVER_NOT_OWNED":
		hint = "Every server must be the main IPv4 address of an instance or a dedicated server of this account."
	case "LB_CONDITIONS_NOT_ACCEPTED":
		hint = "Set accept_labs_conditions = true."
	case "LB_SUSPENDED":
		hint = "Contabo suspended the load balancer, for example because of an abuse report or a late payment. A suspended load balancer cannot change. Contact Contabo."
	}
	if hint != "" && len(diags) > 0 {
		diags[0].Detail += "\n\n" + hint
	}
	return diags
}

// waitForLoadBalancer waits until Contabo has applied the configuration. An
// HTTPS load balancer can stay in waiting_for_dns until its DNS records
// point to it, so that status also ends the wait.
func waitForLoadBalancer(ctx context.Context, client *openapi.APIClient, id string, timeout time.Duration) (*loadBalancerResponse, diag.Diagnostics) {
	var lb *loadBalancerResponse
	err := waitFor(ctx, timeout, pollInterval, func() (bool, error) {
		current, httpResp, err := retrieveLoadBalancer(ctx, client, id)
		if err != nil {
			return false, fmt.Errorf("%s", apiErrorMessage(httpResp, err))
		}
		lb = current
		return current.Status != "pending", nil
	})
	if err != nil {
		return lb, diag.Errorf("the load balancer %s did not leave the status \"pending\": %s", id, err)
	}
	return lb, nil
}

func resourceLoadBalancerCreate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*openapi.APIClient)
	config := loadBalancerConfigFromResource(d)
	config.Region = d.Get("region").(string)
	accepted := d.Get("accept_labs_conditions").(bool)
	config.AcceptedConditions = &loadBalancerConditions{NoSla: accepted, Terms: accepted}

	lb, httpResp, err := createLoadBalancer(ctx, client, config)
	if err != nil {
		return loadBalancerDiags(httpResp, err)
	}
	// Save the id at once: the load balancer exists now, also when the wait
	// below fails.
	d.SetId(lb.Id)

	if _, diags := waitForLoadBalancer(ctx, client, lb.Id, d.Timeout(schema.TimeoutCreate)); diags.HasError() {
		return diags
	}
	return resourceLoadBalancerRead(ctx, d, m)
}

func resourceLoadBalancerRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*openapi.APIClient)
	lb, httpResp, err := retrieveLoadBalancer(ctx, client, d.Id())
	if err != nil {
		if removeFromStateIfNotFound(d, httpResp) {
			return nil
		}
		return loadBalancerDiags(httpResp, err)
	}
	values := loadBalancerValues(lb)
	delete(values, "id")
	diags := setSchemaValues(d, resourceLoadBalancerSchema(), values)
	if diags.HasError() {
		return diags
	}
	if lb.cancelDate() != "" && !d.IsNewResource() {
		diags = append(diags, warningDiag(
			"The load balancer is cancelled",
			fmt.Sprintf("Contabo stops the load balancer %s (%s) on %s. To keep the load balancer, revoke the cancellation in the Customer Control Panel.", lb.Id, lb.Ipv4, lb.cancelDate()),
		))
	}
	return diags
}

// loadBalancerApiFields are the attributes that change the configuration in
// Contabo. A change of the other attributes only changes the state.
var loadBalancerApiFields = []string{"name", "protocol", "port", "algorithm", "hostnames", "redirect_http_to_https", "server"}

func resourceLoadBalancerUpdate(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*openapi.APIClient)
	if !d.HasChanges(loadBalancerApiFields...) {
		return resourceLoadBalancerRead(ctx, d, m)
	}
	config := loadBalancerConfigFromResource(d)
	config.Revision = d.Get("revision").(int)

	_, httpResp, err := updateLoadBalancer(ctx, client, d.Id(), config)
	if err != nil {
		return loadBalancerDiags(httpResp, err)
	}
	if _, diags := waitForLoadBalancer(ctx, client, d.Id(), d.Timeout(schema.TimeoutUpdate)); diags.HasError() {
		return diags
	}
	return resourceLoadBalancerRead(ctx, d, m)
}

func resourceLoadBalancerDelete(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	if !d.Get("cancel_on_destroy").(bool) {
		return diag.Diagnostics{warningDiag(
			"The load balancer keeps running",
			fmt.Sprintf("cancel_on_destroy is false, so Terraform only removed the load balancer %s from the state. The load balancer keeps running.", d.Id()),
		)}
	}
	client := m.(*openapi.APIClient)
	lb, httpResp, err := retrieveLoadBalancer(ctx, client, d.Id())
	if err != nil {
		if isNotFound(httpResp) {
			return nil
		}
		return loadBalancerDiags(httpResp, err)
	}
	cancelDate := lb.cancelDate()
	if cancelDate == "" {
		if lb.SubscriptionId == "" || lb.TenantId == "" {
			return diag.Errorf("the API did not send the subscription of the load balancer %s, so the provider cannot cancel it. Cancel the load balancer in the Customer Control Panel, or set cancel_on_destroy = false", lb.Id)
		}
		cancelDate, httpResp, err = cancelSubscription(ctx, client, lb.TenantId, lb.SubscriptionId)
		if err != nil {
			return loadBalancerDiags(httpResp, err)
		}
	}
	return diag.Diagnostics{warningDiag(
		"The load balancer is cancelled, not deleted",
		fmt.Sprintf("Contabo keeps the load balancer %s (%s) until %s. Until that date, the load balancer still works, and you cannot create another load balancer in the region %s. To use it again, revoke the cancellation in the Customer Control Panel and import the load balancer.", lb.Id, lb.Ipv4, cancelDate, lb.Region),
	)}
}
