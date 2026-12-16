# Find a load balancer by its name, for example to import it.
data "contabo_load_balancer" "web" {
  name = "web"
}

output "load_balancer" {
  value = {
    id     = data.contabo_load_balancer.web.id
    ipv4   = data.contabo_load_balancer.web.ipv4
    status = data.contabo_load_balancer.web.status
  }
}
