package contabo

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// The fake load balancer API follows the behavior of the live Labs API
// (December 2026): one load balancer per region, also a cancelled one;
// servers come back sorted by address; every PUT needs the current revision
// and increases it; a change puts the load balancer into "pending" for a
// short time; there is no DELETE, only the cancellation of the subscription.

// fakeOwnedServerIps are the main addresses of servers "of the account".
var fakeOwnedServerIps = map[string]bool{
	"203.0.113.10": true, "203.0.113.11": true, "203.0.113.12": true,
}

func writeLBError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]interface{}{"statusCode": status, "message": message, "code": code})
}

// pendingPolls is how many reads a load balancer stays "pending" after a
// change.
const fakeLBPendingPolls = 2

func (f *fakeAPI) addLoadBalancer(lb map[string]interface{}) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", f.id())
	base := map[string]interface{}{
		"tenantId": "INT", "customerId": "12345", "id": id, "name": "existing", "region": "EU",
		"ipv4": "198.51.100.7", "protocol": "TCP", "port": 5432, "algorithm": "round_robin",
		"servers": []interface{}{}, "status": "active", "revision": 1,
		"createdAt": time.Now().UTC().Format(time.RFC3339), "subscriptionId": "addon-" + id[len(id)-6:],
		"cancelDate": nil, "_pendingPolls": 0,
	}
	for k, v := range lb {
		base[k] = v
	}
	f.loadBalancers[id] = base
	return id
}

func (f *fakeAPI) loadBalancer(id string) map[string]interface{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return copyMap(f.loadBalancers[id])
}

func fakeLBPublic(lb map[string]interface{}) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range lb {
		if !strings.HasPrefix(k, "_") {
			out[k] = v
		}
	}
	return out
}

// applyLBConfig validates a create or update body like the live API and
// stores it. It returns an error code and message, or "".
func applyLBConfig(lb map[string]interface{}, body map[string]interface{}) (int, string, string) {
	protocol, _ := body["protocol"].(string)
	switch protocol {
	case "HTTP", "HTTPS", "TCP", "TLS":
	default:
		return 400, "LB_BAD_REQUEST", "protocol: protocol must be one of the following values: HTTP, HTTPS, TCP, TLS"
	}
	port := 0
	if p, ok := body["port"].(float64); ok {
		port = int(p)
	}
	if port == 0 {
		if protocol != "HTTP" {
			return 422, "LB_PORT_REQUIRED", "port is required for " + protocol
		}
		port = 80
	}
	if port >= 19000 && port <= 19003 {
		return 422, "LB_SETTING_NOT_ALLOWED", "port is used by the proxy itself and cannot be a listener port"
	}
	hostnames := []string{}
	if raw, ok := body["hostnames"].([]interface{}); ok {
		for _, h := range raw {
			hostnames = append(hostnames, h.(string))
		}
	}
	if len(hostnames) > 0 && protocol != "HTTPS" && protocol != "TLS" {
		return 422, "LB_SETTING_NOT_ALLOWED", "hostnames is not allowed for " + protocol
	}
	if protocol == "HTTPS" && len(hostnames) == 0 {
		return 422, "LB_HOSTNAMES_REQUIRED", "HTTPS needs at least one hostname"
	}
	if _, ok := body["redirectHttpToHttps"]; ok && protocol != "HTTPS" {
		return 422, "LB_SETTING_NOT_ALLOWED", "redirectHttpToHttps is not allowed for " + protocol
	}
	servers := []map[string]interface{}{}
	if raw, ok := body["servers"].([]interface{}); ok {
		for _, s := range raw {
			server := s.(map[string]interface{})
			ip := server["ip"].(string)
			if !fakeOwnedServerIps[ip] {
				return 422, "LB_SERVER_NOT_OWNED", fmt.Sprintf("The address %s is not an IPv4 address of one of your servers.", ip)
			}
			servers = append(servers, map[string]interface{}{"ip": ip, "port": server["port"]})
		}
	}
	if len(servers) > 10 {
		return 422, "LB_PLAN_LIMIT_EXCEEDED", "The Free plan allows at most 10 servers"
	}
	sort.Slice(servers, func(i, j int) bool {
		if servers[i]["ip"] != servers[j]["ip"] {
			return servers[i]["ip"].(string) < servers[j]["ip"].(string)
		}
		return servers[i]["port"].(float64) < servers[j]["port"].(float64)
	})
	serverList := make([]interface{}, 0, len(servers))
	for _, s := range servers {
		serverList = append(serverList, s)
	}
	algorithm, _ := body["algorithm"].(string)
	if algorithm == "" {
		algorithm = "round_robin"
	}
	if name, ok := body["name"].(string); ok && name != "" {
		lb["name"] = name
	} else if _, exists := lb["name"]; !exists {
		lb["name"] = "Load Balancer"
	}
	lb["protocol"] = protocol
	lb["port"] = port
	lb["algorithm"] = algorithm
	lb["servers"] = serverList
	delete(lb, "hostnames")
	delete(lb, "redirectHttpToHttps")
	delete(lb, "certificate")
	if protocol == "HTTPS" || protocol == "TLS" {
		lb["hostnames"] = hostnames
	}
	if protocol == "HTTPS" {
		redirect, _ := body["redirectHttpToHttps"].(bool)
		lb["redirectHttpToHttps"] = redirect
		lb["certificate"] = map[string]interface{}{"state": "pending"}
	}
	lb["status"] = "pending"
	lb["_pendingPolls"] = fakeLBPendingPolls
	return 0, "", ""
}

func (f *fakeAPI) loadBalancerRoutes() {
	m := f.mux

	m.HandleFunc("GET /v1/loadbalancers", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		search := r.URL.Query().Get("search")
		items := []map[string]interface{}{}
		for _, lb := range f.loadBalancers {
			if search == "" || strings.Contains(strings.ToLower(lb["name"].(string)), strings.ToLower(search)) {
				// The list leaves out the subscription, as the live API does.
				item := fakeLBPublic(lb)
				delete(item, "subscriptionId")
				delete(item, "cancelDate")
				items = append(items, item)
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i]["id"].(string) < items[j]["id"].(string) })
		writePage(w, r, items)
	})

	m.HandleFunc("POST /v1/loadbalancers", func(w http.ResponseWriter, r *http.Request) {
		body := readBody(r)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.lbRequests = append(f.lbRequests, body)
		if _, ok := body["revision"]; ok {
			writeLBError(w, 400, "LB_BAD_REQUEST", "revision: property revision should not exist")
			return
		}
		region, _ := body["region"].(string)
		probe := map[string]interface{}{}
		if status, code, message := applyLBConfig(probe, body); code != "" {
			writeLBError(w, status, code, message)
			return
		}
		conditions, _ := body["acceptedConditions"].(map[string]interface{})
		if conditions == nil || conditions["noSla"] != true || conditions["terms"] != true {
			writeLBError(w, 422, "LB_CONDITIONS_NOT_ACCEPTED", "You must accept the no-SLA notice and the general terms")
			return
		}
		for _, lb := range f.loadBalancers {
			if lb["region"] == region {
				writeLBError(w, 409, "LB_LIMIT_REACHED", "During the Lab you can have 1 Load Balancer in this location.")
				return
			}
		}
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", f.id())
		lb := map[string]interface{}{
			"tenantId": "INT", "customerId": "12345", "id": id, "region": region,
			"ipv4": "198.51.100.10", "revision": 1, "createdAt": time.Now().UTC().Format(time.RFC3339),
			"subscriptionId": "addon-" + id[len(id)-6:], "cancelDate": nil,
		}
		applyLBConfig(lb, body)
		f.loadBalancers[id] = lb
		// The create response has no subscription yet, as the live API.
		created := fakeLBPublic(lb)
		delete(created, "subscriptionId")
		delete(created, "cancelDate")
		writeData(w, http.StatusCreated, created)
	})

	m.HandleFunc("GET /v1/loadbalancers/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		lb, ok := f.loadBalancers[r.PathValue("id")]
		if !ok {
			writeLBError(w, 404, "LB_NOT_FOUND", "The Load Balancer was not found.")
			return
		}
		if polls, _ := lb["_pendingPolls"].(int); polls > 0 {
			lb["_pendingPolls"] = polls - 1
		} else if lb["status"] == "pending" {
			lb["status"] = "active"
			if lb["protocol"] == "HTTPS" {
				lb["status"] = "waiting_for_dns"
			}
		}
		writeData(w, http.StatusOK, fakeLBPublic(lb))
	})

	m.HandleFunc("PUT /v1/loadbalancers/{id}", func(w http.ResponseWriter, r *http.Request) {
		body := readBody(r)
		f.mu.Lock()
		defer f.mu.Unlock()
		lb, ok := f.loadBalancers[r.PathValue("id")]
		if !ok {
			writeLBError(w, 404, "LB_NOT_FOUND", "The Load Balancer was not found.")
			return
		}
		f.lbRequests = append(f.lbRequests, body)
		revision, ok := body["revision"].(float64)
		if !ok {
			writeLBError(w, 400, "LB_BAD_REQUEST", "revision: revision must not be greater than 2147483647")
			return
		}
		for _, forbidden := range []string{"region", "acceptedConditions", "ipv4"} {
			if _, ok := body[forbidden]; ok {
				writeLBError(w, 400, "LB_BAD_REQUEST", forbidden+": property "+forbidden+" should not exist")
				return
			}
		}
		if int(revision) != lb["revision"].(int) {
			writeLBError(w, 409, "LB_CHANGED_BY_OTHERS", "The Load Balancer was changed meanwhile. Please load it again and repeat your change.")
			return
		}
		updated := copyMap(lb)
		if status, code, message := applyLBConfig(updated, body); code != "" {
			writeLBError(w, status, code, message)
			return
		}
		updated["revision"] = lb["revision"].(int) + 1
		f.loadBalancers[r.PathValue("id")] = updated
		writeData(w, http.StatusOK, fakeLBPublic(updated))
	})

	m.HandleFunc("POST /v1/subscriptions/cancel/{tenantId}/{subscriptionId}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, lb := range f.loadBalancers {
			if lb["subscriptionId"] == r.PathValue("subscriptionId") && lb["tenantId"] == r.PathValue("tenantId") {
				lb["cancelDate"] = "2027-01-15T11:00:00.000Z"
				writeData(w, http.StatusCreated, map[string]interface{}{"tenantId": "INT", "customerId": "12345", "cancelDate": "2027-01-15"})
				return
			}
		}
		writeAPIError(w, 404, "Entry Subscription not found")
	})

	m.HandleFunc("DELETE /v1/subscriptions/revoke/{tenantId}/{subscriptionId}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, lb := range f.loadBalancers {
			if lb["subscriptionId"] == r.PathValue("subscriptionId") {
				lb["cancelDate"] = nil
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		writeAPIError(w, 404, "Entry Subscription not found")
	})
}
