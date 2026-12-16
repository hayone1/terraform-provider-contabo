# Changelog

This file lists every release of the `hayone1/contabo` distribution. The version numbers of the distribution do not follow the version numbers of the official provider. Each release names the version of the official provider that the release is based on.

## v0.4.0 (not released yet)

This release is based on version `v0.1.44` of the official provider. This release adds the load balancer of Contabo Labs.

### New resources

- `contabo_load_balancer` manages a load balancer. **This feature is not stable.** The load balancer is part of Contabo Labs: Contabo can change the load balancer or its API at any time, and Contabo gives no SLA. The public API specification of Contabo does not describe the load balancer yet, so the provider calls the API that the Customer Control Panel uses. The resource supports the protocols `HTTP`, `HTTPS`, `TCP` and `TLS`, hostnames, the redirect from HTTP to HTTPS, the algorithms `round_robin` and `least_conn`, and up to 10 servers. Every update sends the revision that Terraform read, so that the provider does not overwrite a change that someone else made in the meantime. You can import an existing load balancer by its id.

### New data sources

- `contabo_load_balancer` reads a load balancer by its id or by its name. This data source is also not stable.

### Things to know

- You must set `accept_labs_conditions = true` to create a load balancer. With this value, you accept the no-SLA notice of Contabo Labs and the general terms of Contabo. The Customer Control Panel asks for the same acceptance.
- During the Labs phase, Contabo allows only 1 load balancer in each location, and the only location is `EU`.
- Contabo has no API call that deletes a load balancer at once. Destroying the resource cancels the load balancer, and Contabo keeps a cancelled load balancer for about 1 more month. During that time, you cannot create another load balancer. Set `cancel_on_destroy = false` to keep the load balancer when Terraform destroys the resource.
- The provider was tested against the live API on 2026-12-16: import, updates between `TLS` and `HTTPS` with a certificate from Let's Encrypt, the redirect, changes of the servers without a failed request, the cancellation and the revocation of the cancellation.

## v0.3.4 (2026-11-06)

This release is based on version `v0.1.44` of the official provider. This release adds a resource that restarts an instance.

### New resources

- `contabo_instance_restart` restarts an instance through the Contabo API when Terraform creates the resource, and again whenever a value in `triggers` changes. The provider waits until the instance runs again. The restart also works when the operating system of the instance no longer responds, for example after a script wrote a new disk image over the running system. Destroying the resource does nothing to the instance.

## v0.3.3 (2026-11-06)

This release is based on version `v0.1.44` of the official provider. This release fixes the `contabo_private_network` data source.

### Fixes

- The `contabo_private_network` data source failed on every network that had members. The error was `instances.0.instance_id: '' expected type 'string', got unconvertible type 'int64'`. The schema declared `instances.instance_id` as a string, but the provider wrote a number. The attribute is now a number, as in the `contabo_private_network` resource.

### Things to know

- Configurations that compare `instances[*].instance_id` of the data source with a string need `tostring()` now. Earlier versions never returned a value, because every read failed.

## v0.3.2 (2026-11-06)

This release is based on version `v0.1.44` of the official provider. This release changes no code.

### Fixes

- The OpenTofu Registry did not show the documentation of the provider. The documentation page answered "451 Unavailable for Legal Reasons". The license detector of the registry found the MIT license with a confidence of only 97.5 percent, because the file `LICENSE` had no title and an unusual form of the copyright lines. The registry then also listed a similar license that the OpenTofu project does not allow. The file `LICENSE` now has the standard form of the MIT license, and the detector finds the MIT license with a confidence of 100 percent. The license itself did not change.

## v0.3.1 (2026-11-06)

This release is based on version `v0.1.44` of the official provider. This release fixes the `contabo_object_storage_bucket` resource.

### Fixes

- An update of a `contabo_object_storage_bucket` resource turned public sharing off when the update did not change `public_sharing`. A change of `name` or `object_storage_id` started such an update, so the old bucket became private, and the update then failed. A public bucket that serves a Kubernetes service account issuer stopped working in this way.
- A change of `name` or `object_storage_id` now replaces the bucket. Contabo cannot rename a bucket or move a bucket to another object storage.
- A change of `public_sharing` now shows `public_sharing_link` as unknown in the plan. Earlier versions kept the old link in the plan, and the next plan showed the new link as a change.

### Things to know

- Terraform deletes the old bucket when it replaces the bucket. Remove the old bucket from the state with `terraform state rm` before the change if the old bucket must stay online, for example during the move of a Kubernetes service account issuer.

## v0.3.0 (2026-11-05)

This release is based on version `v0.1.44` of the official provider. This release adds what a Kubernetes cluster on Contabo needs for workload identity: a public bucket can now act as the service account issuer of the cluster.

### New resources

- `contabo_object_storage_object` uploads a small object, such as a JSON document, into a bucket. The provider reads the S3 keys of its API user from the Contabo API, so you do not need the `aws` or `minio` provider. The resource sets `Content-Type` and `Cache-Control`, finds changes that someone makes outside of Terraform, and supports import with the id `<object_storage_id>/<bucket>/<key>`.

### New data sources

- `contabo_kubernetes_oidc_documents` computes the discovery document and the key set (JWKS) of a Kubernetes service account issuer from the service account key. The documents are identical to the documents that kube-apiserver serves, so you can publish them before the cluster exists. The data source does not call the Contabo API.

### Fixes

- The `contabo_object_storage_bucket` data source failed on every read with the error `Invalid address to set: []string{"id"}`. The data source now works.
- The `contabo_object_storage_bucket` data source now reads `public_sharing` and `public_sharing_link` from the bucket. Earlier versions returned the value from the configuration and an empty link. A value for `public_sharing` in the configuration is now ignored.
- The `contabo_object_storage_bucket` data source now reports an error when the bucket does not exist.

### Things to know

- Contabo serves public buckets through a cache. An object without a `Cache-Control` header can stay in that cache for a long time after a change, and you cannot empty the cache. A test on 2026-11-05 showed that the cache respects `Cache-Control: public, max-age=60`. Set `cache_control` on every public object that you plan to change.

## v0.2.1 (2026-11-05)

This release is based on version `v0.1.44` of the official provider. This release only changes the documentation. The provider code is the same as in `v0.2.0`.

- The README and the provider page on the registry now explain what this provider adds: the resources and data sources that the official provider does not have, the bugs that this provider fixes, and how this provider handles paid products.
- The new file RELEASING.md explains how to publish a release.

## v0.2.0 (2026-11-05)

This release is based on version `v0.1.44` of the official provider. This release is the first release of the distribution.

### Behavior changes to check when you move from `contabo/contabo`

- `contabo_instance`: The provider now orders the add-ons in `add_ons` when the provider creates an instance. The official provider ignored the `add_ons` setting. When you add private networking (add-on `1477`) or automated backup (add-on `2214`) to an existing instance, the provider now orders the add-on through the upgrade API. When you add any other add-on to an existing instance, the plan fails, because the API cannot add that add-on. When you set `add_ons`, the state lists only the add-ons from your configuration.
- `contabo_instance`: When you change `product_id` or `region` of an existing instance, the plan now fails with an error. The official provider silently ignored such a change.
- `contabo_instance`: A reinstall now sends the values of `user_data`, `ssh_keys`, `root_password`, `default_user` and `application_id` from your configuration. The official provider sent only the values that had changed, so the reinstalled server lost the other values.
- `contabo_instance`: When you adopt an instance with `existing_instance_id`, the provider no longer reinstalls the instance.
- `contabo_instance`: The new setting `cancel_on_destroy` decides whether destroying the resource cancels the instance. The default value is `true`, which matches the old behavior.
- `contabo_firewall`: A rule without an `action` value is now created with the action `accept`, and a rule without a `status` value is now created with the status `active`. The official provider silently skipped such rules. A rule for every protocol shows the protocol `any`. The `rules` setting accepts one block. The `instances_status` attribute is now read-only. The provider no longer shows the "Block all traffic" rule that the API adds to the end of every firewall.
- `contabo_firewall` data source: The data source now finds a firewall by `id` or by `name`. All other attributes of the data source are read-only.
- `contabo_object_storage`: The `region` setting accepts the short region code (for example `EU`) and the region name (for example `European Union`). When you change the region of an existing object storage, the plan fails with an error.
- All resources: When someone deletes a resource outside of Terraform, the provider removes the resource from the state. The official provider failed the plan instead.
- The provider stores its login token in the folder `~/.cache/contabo/terraform/`. The provider now keeps one token file for each combination of token URL, client id and user. The environment variable `CNTB_TOKEN_CACHE_DIR` moves the token files to a different folder.

### Fixes

- The API client builds from the current API specification. This fix comes from pull request #57 of the official repository.
- The provider can read, import and create firewalls that protect instances. The API returns the list of instances as text that contains JSON (for example `"[203235786]"`), and the official provider could not read that text. This fix closes issues #52 and #56.
- The provider no longer crashes when a firewall rule has an empty `src_cidr` block. This fix closes issue #56.
- A reinstall keeps the `user_data` value (issue #49) and the `default_user` value (issues #45 and #47).
- The provider reports errors when a change of the display name or a reinstall of an instance fails.
- You can destroy an instance that you adopted with `existing_instance_id`. This fix closes issue #38.
- An imported object storage no longer shows changes in every plan. This fix closes issue #34.
- When you change the instances of a firewall, the provider now adds and removes only the changed instances. The official provider first removed every instance from the firewall, so the instances were unprotected for a moment.
- The provider waits for new instances and for image downloads with a time limit. The official provider waited without a limit.
- The provider no longer crashes when reading an image fails or when an object storage is missing.
- Error messages from the API now show the request and the real HTTP status code.
- During a long `terraform apply`, the provider logs in again when the login token expires.

### New resources

- `contabo_dns_zone`, `contabo_dns_record` and `contabo_ptr_record` manage DNS zones, DNS records and reverse DNS records. These resources come from pull request #59 of the official repository.
- `contabo_instance_reinstall` reinstalls an instance.
- `contabo_vip_assignment` assigns a virtual IP address to an instance.
- `contabo_role` manages the roles of your account.
- `contabo_user` manages the users of your account.
- `contabo_instance_vnc` sets the password of the VNC console of an instance. The API cannot turn the VNC console off, so a strong password is the best protection. This resource answers part of issue #51.

### New data sources

- `contabo_dns_zone` and `contabo_ptr_record` read DNS zones and reverse DNS records. These data sources come from pull request #59 of the official repository.
- `contabo_instances` lists instances. This data source closes issue #54.
- `contabo_vip` and `contabo_vips` read virtual IP addresses.
- `contabo_object_storage_credentials` reads the S3 keys of the API user.
- `contabo_image_stats` reads how much custom image storage is used and how much is free.
- `contabo_instance_available_products` lists the products that an instance can be upgraded to.
- `contabo_instance_vnc` reads the VNC settings of an instance. This data source answers part of issue #51.
- `contabo_role`, `contabo_api_permissions` and `contabo_users` read roles, API permissions and users.

### Other changes

- You can import a `contabo_object_storage_bucket` resource. This change comes from pull request #58 of the official repository.
- The `contabo_instance` resource has the new attributes `region_name`, `data_center`, `product_name` and `application_id`. The provider now reads the `default_user` value from the API.
- Instances, firewalls, reinstalls and images have time limits that you can change with a `timeouts` block.
- The provider uses version 2.40 of terraform-plugin-sdk.
