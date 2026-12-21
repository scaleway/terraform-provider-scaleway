Manages the Audit Trail trail of a Scaleway Organization. The trail defines the Cockpit destination to which Audit Trail events are forwarded.

Audit Trail is an Organization-level resource: a single trail exists per Organization. Refer to the Audit Trail [documentation](https://www.scaleway.com/en/docs/audit-trail/) and [API documentation](https://www.scaleway.com/en/developers/api/audit-trail/) for more information.

Destroying this resource only removes the `cockpit` destination through an update, which disables the forwarding of Audit Trail events (the trail itself remains in the Organization).
