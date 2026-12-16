package contabo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"contabo.com/openapi"
)

// The load balancer API is part of the Contabo Labs program. The public API
// specification does not describe it yet, so the provider calls it directly.
// The shapes below come from the live API (December 2026):
//
//	GET  /v1/loadbalancers                 list, filters: search, status, protocol, algorithm, instanceIpv4
//	POST /v1/loadbalancers                 create; needs acceptedConditions {noSla, terms}
//	GET  /v1/loadbalancers/{id}            read
//	PUT  /v1/loadbalancers/{id}            replace the whole configuration; needs the current revision
//	GET  /v1/loadbalancers/regions         regions that offer load balancers
//	POST /v1/subscriptions/cancel/{tenantId}/{subscriptionId}   cancel (there is no DELETE)
//	DELETE /v1/subscriptions/revoke/{tenantId}/{subscriptionId} revoke a cancellation

const loadBalancersPath = "/v1/loadbalancers"

// Values that the API accepts.
var (
	loadBalancerProtocols  = []string{"HTTP", "HTTPS", "TCP", "TLS"}
	loadBalancerAlgorithms = []string{"round_robin", "least_conn"}
	// The proxy of the load balancer uses these ports itself.
	loadBalancerReservedPorts = []int{19000, 19001, 19002, 19003}
)

const (
	loadBalancerMaxServers   = 10
	loadBalancerMaxHostnames = 16
)

type loadBalancerServer struct {
	Ip   string `json:"ip"`
	Port int    `json:"port"`
}

type loadBalancerConditions struct {
	NoSla bool `json:"noSla"`
	Terms bool `json:"terms"`
}

// loadBalancerCertificate is the TLS certificate that the load balancer gets
// for the hostnames of an HTTPS load balancer. The API only sends it for
// HTTPS. The fields are kept loose, because the Labs API may still change.
type loadBalancerCertificate struct {
	State      string `json:"state"`
	ValidUntil string `json:"validUntil"`
	RenewAt    string `json:"renewAt"`
	Error      string `json:"error"`
}

type loadBalancerResponse struct {
	TenantId            string                   `json:"tenantId"`
	CustomerId          string                   `json:"customerId"`
	Id                  string                   `json:"id"`
	Name                string                   `json:"name"`
	Region              string                   `json:"region"`
	Ipv4                string                   `json:"ipv4"`
	Protocol            string                   `json:"protocol"`
	Port                int                      `json:"port"`
	Algorithm           string                   `json:"algorithm"`
	Hostnames           []string                 `json:"hostnames"`
	RedirectHttpToHttps *bool                    `json:"redirectHttpToHttps"`
	Servers             []loadBalancerServer     `json:"servers"`
	Status              string                   `json:"status"`
	Revision            int                      `json:"revision"`
	CreatedAt           string                   `json:"createdAt"`
	SubscriptionId      string                   `json:"subscriptionId"`
	CancelDate          *string                  `json:"cancelDate"`
	Certificate         *loadBalancerCertificate `json:"certificate"`
}

// loadBalancerConfig is the body of a create or an update. Create also sends
// region and acceptedConditions; update sends revision instead.
type loadBalancerConfig struct {
	Name                string                  `json:"name,omitempty"`
	Region              string                  `json:"region,omitempty"`
	Protocol            string                  `json:"protocol"`
	Port                int                     `json:"port,omitempty"`
	Algorithm           string                  `json:"algorithm,omitempty"`
	Hostnames           []string                `json:"hostnames,omitempty"`
	RedirectHttpToHttps *bool                   `json:"redirectHttpToHttps,omitempty"`
	Servers             []loadBalancerServer    `json:"servers"`
	AcceptedConditions  *loadBalancerConditions `json:"acceptedConditions,omitempty"`
	Revision            int                     `json:"revision,omitempty"`
}

// loadBalancerApiError is the error body of the load balancer API. It adds a
// machine-readable code (for example LB_LIMIT_REACHED) to the usual message.
type loadBalancerApiError struct {
	StatusCode int                    `json:"statusCode"`
	Message    string                 `json:"message"`
	Code       string                 `json:"code"`
	Details    map[string]interface{} `json:"details"`
}

func loadBalancerErrorCode(httpResp *http.Response) loadBalancerApiError {
	var apiErr loadBalancerApiError
	_ = json.Unmarshal(readResponseBody(httpResp), &apiErr)
	return apiErr
}

func loadBalancerPath(id string) string {
	return loadBalancersPath + "/" + url.PathEscape(id)
}

func decodeOneLoadBalancer(raw struct {
	Data []loadBalancerResponse `json:"data"`
}) (*loadBalancerResponse, error) {
	if len(raw.Data) != 1 {
		return nil, fmt.Errorf("expected one load balancer in the API response, got %d", len(raw.Data))
	}
	return &raw.Data[0], nil
}

func retrieveLoadBalancer(ctx context.Context, client *openapi.APIClient, id string) (*loadBalancerResponse, *http.Response, error) {
	var res struct {
		Data []loadBalancerResponse `json:"data"`
	}
	httpResp, err := apiRequest(ctx, client, http.MethodGet, loadBalancerPath(id), nil, nil, &res)
	if err != nil {
		return nil, httpResp, err
	}
	lb, err := decodeOneLoadBalancer(res)
	return lb, httpResp, err
}

func createLoadBalancer(ctx context.Context, client *openapi.APIClient, config loadBalancerConfig) (*loadBalancerResponse, *http.Response, error) {
	var res struct {
		Data []loadBalancerResponse `json:"data"`
	}
	httpResp, err := apiRequest(ctx, client, http.MethodPost, loadBalancersPath, nil, config, &res)
	if err != nil {
		return nil, httpResp, err
	}
	lb, err := decodeOneLoadBalancer(res)
	return lb, httpResp, err
}

func updateLoadBalancer(ctx context.Context, client *openapi.APIClient, id string, config loadBalancerConfig) (*loadBalancerResponse, *http.Response, error) {
	var res struct {
		Data []loadBalancerResponse `json:"data"`
	}
	httpResp, err := apiRequest(ctx, client, http.MethodPut, loadBalancerPath(id), nil, config, &res)
	if err != nil {
		return nil, httpResp, err
	}
	lb, err := decodeOneLoadBalancer(res)
	return lb, httpResp, err
}

func listLoadBalancers(ctx context.Context, client *openapi.APIClient, query url.Values) ([]loadBalancerResponse, *http.Response, error) {
	var lbs []loadBalancerResponse
	httpResp, err := listAll(ctx, client, loadBalancersPath, query, func(body []byte) (int64, error) {
		var page struct {
			Data       []loadBalancerResponse `json:"data"`
			Pagination pagination             `json:"_pagination"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return 0, err
		}
		lbs = append(lbs, page.Data...)
		return page.Pagination.TotalPages, nil
	})
	return lbs, httpResp, err
}

// cancelSubscription cancels a subscription, for example the subscription of
// a load balancer. Contabo keeps the product until the returned cancel date.
func cancelSubscription(ctx context.Context, client *openapi.APIClient, tenantId, subscriptionId string) (string, *http.Response, error) {
	var res struct {
		Data []struct {
			CancelDate string `json:"cancelDate"`
		} `json:"data"`
	}
	path := fmt.Sprintf("/v1/subscriptions/cancel/%s/%s", url.PathEscape(tenantId), url.PathEscape(subscriptionId))
	httpResp, err := apiRequest(ctx, client, http.MethodPost, path, nil, map[string]interface{}{}, &res)
	if err != nil {
		return "", httpResp, err
	}
	if len(res.Data) == 0 {
		return "", httpResp, nil
	}
	return res.Data[0].CancelDate, httpResp, nil
}

// revokeSubscriptionCancellation takes back the cancellation of a subscription.
func revokeSubscriptionCancellation(ctx context.Context, client *openapi.APIClient, tenantId, subscriptionId string) (*http.Response, error) {
	path := fmt.Sprintf("/v1/subscriptions/revoke/%s/%s", url.PathEscape(tenantId), url.PathEscape(subscriptionId))
	return apiRequest(ctx, client, http.MethodDelete, path, nil, nil, nil)
}

// cancelDate returns the cancel date of the load balancer, or "" when the
// load balancer is not cancelled.
func (lb loadBalancerResponse) cancelDate() string {
	if lb.CancelDate == nil {
		return ""
	}
	return *lb.CancelDate
}

func (lb loadBalancerResponse) redirect() bool {
	return lb.RedirectHttpToHttps != nil && *lb.RedirectHttpToHttps
}

// loadBalancerProtocolAllowsHostnames reports whether a protocol takes
// hostnames: HTTPS needs them, TLS takes them for SNI routing.
func loadBalancerProtocolAllowsHostnames(protocol string) bool {
	return protocol == "HTTPS" || protocol == "TLS"
}

// loadBalancerProtocolNeedsPort reports whether the API needs a port for
// the protocol. HTTP uses port 80 when no port is given.
func loadBalancerProtocolNeedsPort(protocol string) bool {
	return protocol != "HTTP"
}

func isReservedLoadBalancerPort(port int) bool {
	for _, reserved := range loadBalancerReservedPorts {
		if port == reserved {
			return true
		}
	}
	return false
}

// validLoadBalancerName is the rule of the API: 1 to 64 characters, letters,
// digits, space, dash and underscore.
func validLoadBalancerName(name string) bool {
	if len(name) < 1 || len(name) > 64 {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == ' ', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// validLoadBalancerHostname is the rule of the API: a lowercase DNS name
// without a wildcard.
func validLoadBalancerHostname(hostname string) bool {
	if hostname == "" || len(hostname) > 253 || hostname != strings.ToLower(hostname) {
		return false
	}
	labels := strings.Split(strings.TrimSuffix(hostname, "."), ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}
