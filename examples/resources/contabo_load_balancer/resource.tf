# The load balancer is a Contabo Labs product: it is not stable, and Contabo
# gives no SLA. During the Labs phase, you can have only 1 load balancer.

# TLS passthrough: the load balancer sends the TLS connections on port 443 to
# the web servers, and the web servers keep their own certificates.
resource "contabo_load_balancer" "web" {
  accept_labs_conditions = true
  name                   = "web"
  protocol               = "TLS"
  port                   = 443

  server {
    ip   = contabo_instance.web_1.ip_config[0].v4[0].ip
    port = 443
  }
  server {
    ip   = contabo_instance.web_2.ip_config[0].v4[0].ip
    port = 443
  }
}

# Point the domain to the load balancer.
resource "contabo_dns_record" "www" {
  zone_name = "example.com"
  name      = "www"
  type      = "A"
  ttl       = 300
  data      = contabo_load_balancer.web.ipv4
}

# Another choice: the load balancer ends TLS with a certificate from Contabo,
# redirects HTTP to HTTPS, and sends plain HTTP to port 80 of the servers.
# Contabo can only get the certificate after the DNS records of the hostnames
# point to the load balancer.
#
# resource "contabo_load_balancer" "web" {
#   accept_labs_conditions = true
#   protocol               = "HTTPS"
#   port                   = 443
#   hostnames              = ["example.com", "www.example.com"]
#   redirect_http_to_https = true
#
#   server {
#     ip   = contabo_instance.web_1.ip_config[0].v4[0].ip
#     port = 80
#   }
# }
