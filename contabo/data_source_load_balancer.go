package contabo

import (
	"context"
	"fmt"
	"net/url"

	"contabo.com/openapi"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

func dataSourceLoadBalancer() *schema.Resource {
	computed := func(t schema.ValueType, description string) *schema.Schema {
		return &schema.Schema{Type: t, Computed: true, Description: description}
	}
	serverElem := &schema.Resource{
		Schema: map[string]*schema.Schema{
			"ip":   computed(schema.TypeString, "The IPv4 address of the server."),
			"port": computed(schema.TypeInt, "The port of the server that gets the traffic."),
		},
	}
	return &schema.Resource{
		Description: loadBalancerLabsNotice + "\n\n" +
			"This data source reads a load balancer, found by its id or by its name. Use the data source to find the id of an existing load balancer, for example before you import the load balancer.\n\n" +
			loadBalancerLimitsNotice,
		ReadContext: dataSourceLoadBalancerRead,
		Schema: map[string]*schema.Schema{
			"id": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ExactlyOneOf: []string{"id", "name"},
				Description:  "The id of the load balancer. Set either `id` or `name`.",
			},
			"name": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ExactlyOneOf: []string{"id", "name"},
				Description:  "The name of the load balancer. Set either `id` or `name`. The name must match exactly 1 load balancer.",
			},
			"region":                 computed(schema.TypeString, "The location of the load balancer."),
			"protocol":               computed(schema.TypeString, "The protocol of the listener: `HTTP`, `HTTPS`, `TCP` or `TLS`."),
			"port":                   computed(schema.TypeInt, "The port on which the load balancer listens."),
			"algorithm":              computed(schema.TypeString, "How the load balancer selects a server: `round_robin` or `least_conn`."),
			"hostnames":              {Type: schema.TypeSet, Computed: true, Elem: &schema.Schema{Type: schema.TypeString}, Description: "The hostnames of the load balancer."},
			"redirect_http_to_https": computed(schema.TypeBool, "Whether an `HTTPS` load balancer redirects port 80 to HTTPS."),
			"servers":                {Type: schema.TypeList, Computed: true, Elem: serverElem, Description: "The servers that get the traffic."},
			"ipv4":                   computed(schema.TypeString, "The public IPv4 address of the load balancer."),
			"status":                 computed(schema.TypeString, "The status: `pending`, `waiting_for_dns`, `active` or `suspended`."),
			"revision":               computed(schema.TypeInt, "The revision of the configuration."),
			"created_at":             computed(schema.TypeString, "The time when the load balancer was created."),
			"subscription_id":        computed(schema.TypeString, "The id of the subscription of the load balancer."),
			"cancel_date":            computed(schema.TypeString, "The date on which Contabo stops a cancelled load balancer. The value is empty when the load balancer is not cancelled."),
			"tenant_id":              computed(schema.TypeString, "The tenant of the account."),
			"customer_id":            computed(schema.TypeString, "The customer number of the account."),
			"certificate_state":      computed(schema.TypeString, "Only for `HTTPS`: the state of the certificate."),
		},
	}
}

func dataSourceLoadBalancerRead(ctx context.Context, d *schema.ResourceData, m interface{}) diag.Diagnostics {
	client := m.(*openapi.APIClient)
	var lb *loadBalancerResponse

	if id, ok := d.GetOk("id"); ok && id.(string) != "" {
		found, httpResp, err := retrieveLoadBalancer(ctx, client, id.(string))
		if err != nil {
			return loadBalancerDiags(httpResp, err)
		}
		lb = found
	} else {
		name := d.Get("name").(string)
		all, httpResp, err := listLoadBalancers(ctx, client, url.Values{"search": []string{name}})
		if err != nil {
			return loadBalancerDiags(httpResp, err)
		}
		var matches []loadBalancerResponse
		for _, candidate := range all {
			if candidate.Name == name {
				matches = append(matches, candidate)
			}
		}
		switch len(matches) {
		case 0:
			return diag.Errorf("no load balancer has the name %q", name)
		case 1:
			// The list does not always carry every attribute (for example
			// the subscription), so read the load balancer itself.
			found, httpResp, err := retrieveLoadBalancer(ctx, client, matches[0].Id)
			if err != nil {
				return loadBalancerDiags(httpResp, err)
			}
			lb = found
		default:
			return diag.FromErr(fmt.Errorf("%d load balancers have the name %q; use the id instead", len(matches), name))
		}
	}

	d.SetId(lb.Id)
	values := loadBalancerValues(lb)
	delete(values, "id")
	return setSchemaValues(d, dataSourceLoadBalancer().Schema, values)
}
