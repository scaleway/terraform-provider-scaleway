---
subcategory: "Load Balancers"
page_title: "Scaleway: scaleway_lb_frontend_certificate"
---

# Resource: scaleway_lb_frontend_certificate

Binds a Scaleway Load Balancer certificate to a frontend, independently from the frontend's lifecycle.

This lets a shared frontend be managed in one Terraform configuration, while each application binds its own certificate from another configuration.
The frontend must set `external_certificates = true` so that it does not remove certificates bound through this resource.

For more information, see the [main documentation](https://www.scaleway.com/en/docs/load-balancer/how-to/add-certificate/) or [API documentation](https://www.scaleway.com/en/developers/api/load-balancer/zoned-api/#path-frontends-update-a-frontend).

## Example Usage

### Basic

```terraform
# In the shared configuration
resource "scaleway_lb_frontend" "common" {
  lb_id                 = scaleway_lb.main.id
  backend_id            = scaleway_lb_backend.default.id
  inbound_port          = 443
  external_certificates = true
}

# In the application configuration
data "scaleway_lb_frontend" "common" {
  frontend_id = "fr-par-1/11111111-1111-1111-1111-111111111111"
}

resource "scaleway_lb_certificate" "app" {
  lb_id = data.scaleway_lb_frontend.common.lb_id
  name  = "app"
  letsencrypt {
    common_name = "app.example.com"
  }
}

resource "scaleway_lb_frontend_certificate" "app" {
  frontend_id    = data.scaleway_lb_frontend.common.id
  certificate_id = scaleway_lb_certificate.app.id
}
```

## Argument Reference

The following arguments are supported:

- `frontend_id` - (Required, Forces new resource) The ID of the Load Balancer frontend.
- `certificate_id` - (Required, Forces new resource) The ID of the Load Balancer certificate to bind to the frontend.
- `zone` - (Optional, Computed, Forces new resource) The [zone](../guides/regions_and_zones.md#zones) of the frontend. Defaults to the zone of `frontend_id`, or the [provider](../index.md#arguments-reference) `zone`.

## Attributes Reference

In addition to all arguments above, the following attributes are exported:

- `id` - The ID of the association in the format `{zone}/{frontend_id}/{certificate_id}`.

## Import

Load Balancer frontend certificate associations can be imported using `{zone}/{frontend_id}/{certificate_id}`, e.g.

```bash
terraform import scaleway_lb_frontend_certificate.app fr-par-1/11111111-1111-1111-1111-111111111111/22222222-2222-2222-2222-222222222222
```
