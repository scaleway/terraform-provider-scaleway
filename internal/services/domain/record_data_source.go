package domain

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	domain "github.com/scaleway/scaleway-sdk-go/api/domain/v2beta1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/datasource"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/domain_record_data_source.md
var recordDataSourceDescription string

func DataSourceRecord() *schema.Resource {
	// Generate datasource schema from resource
	dsSchema := datasource.SchemaFromResourceSchema(ResourceRecord().SchemaFunc())

	// Set 'Optional' schema elements
	datasource.AddOptionalFieldsToSchema(dsSchema, "dns_zone", "name", "type", "data", "project_id")

	datasource.SchemaField(dsSchema, "name").ConflictsWith = []string{"record_id"}
	datasource.SchemaField(dsSchema, "type").ConflictsWith = []string{"record_id"}
	datasource.SchemaField(dsSchema, "data").ConflictsWith = []string{"record_id"}
	dsSchema["record_id"] = &schema.Schema{
		Type:             schema.TypeString,
		Optional:         true,
		Description:      "The ID of the record (UUID or dns_zone/uuid format)",
		ValidateDiagFunc: verify.IsUUIDorUUIDWithLocality(),
		ConflictsWith:    []string{"name", "type", "data"},
	}

	return &schema.Resource{
		Description: recordDataSourceDescription,
		ReadContext: DataSourceRecordRead,
		Schema:      dsSchema,
	}
}

func DataSourceRecordRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	domainAPI := NewDomainAPI(m)
	dnsZone := d.Get("dns_zone").(string)

	recordIDRaw, ok := d.GetOk("record_id")
	if !ok { // Get Record by dns_zone, name, type and data.
		res, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.ListDNSZoneRecordsResponse, error) {
			return domainAPI.ListDNSZoneRecords(&domain.ListDNSZoneRecordsRequest{
				DNSZone:   dnsZone,
				Name:      d.Get("name").(string),
				Type:      domain.RecordType(d.Get("type").(string)),
				ProjectID: types.ExpandStringPtr(d.Get("project_id")),
			}, scw.WithContext(ctx), scw.WithAllPages())
		})
		if err != nil {
			return diag.FromErr(err)
		}

		if len(res.Records) == 0 {
			return diag.FromErr(fmt.Errorf("no record found with the type %s", d.Get("type")))
		}

		var record *domain.Record

		for i := range res.Records {
			if res.Records[i].Data == d.Get("data").(string) {
				if record != nil {
					return diag.FromErr(fmt.Errorf("more than one record found with this name: %s, type: %s and data: %s", d.Get("name"), d.Get("type"), d.Get("data")))
				}

				record = res.Records[i]
			}
		}

		if record == nil {
			return diag.FromErr(fmt.Errorf("no record found with the type this name: %s, type: %s and data: %s", d.Get("name"), d.Get("type"), d.Get("data")))
		}

		return readRecordIntoState(ctx, d, domainAPI, dnsZone, record.ID)
	}

	recordIDStr := recordIDRaw.(string)

	var recordID string

	if zone, id, err := locality.ParseLocalizedID(recordIDStr); err == nil {
		dnsZone = zone
		recordID = id
	} else {
		recordID = locality.ExpandID(recordIDStr)
	}

	return readRecordIntoState(ctx, d, domainAPI, dnsZone, recordID)
}

func readRecordIntoState(ctx context.Context, d *schema.ResourceData, domainAPI *domain.API, dnsZone, recordID string) diag.Diagnostics {
	res, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.ListDNSZoneRecordsResponse, error) {
		return domainAPI.ListDNSZoneRecords(&domain.ListDNSZoneRecordsRequest{
			DNSZone: dnsZone,
			ID:      &recordID,
		}, scw.WithAllPages(), scw.WithContext(ctx))
	})
	if err != nil {
		if httperrors.Is404(err) || httperrors.Is403(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	if len(res.Records) == 0 {
		d.SetId("")

		return nil
	}

	record := res.Records[0]

	// Data sources do not support Identity schema; use SetId directly.
	d.SetId(fmt.Sprintf("%s/%s", dnsZone, record.ID))

	dnsZones, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.ListDNSZonesResponse, error) {
		return domainAPI.ListDNSZones(&domain.ListDNSZonesRequest{DNSZones: []string{dnsZone}}, scw.WithAllPages(), scw.WithContext(ctx))
	})
	if err != nil {
		if httperrors.Is404(err) || httperrors.Is403(err) {
			return nil
		}

		return diag.FromErr(err)
	}

	projectID := dnsZones.DNSZones[0].ProjectID

	_ = d.Set("root_zone", dnsZones.DNSZones[0].Subdomain == "")
	_ = d.Set("dns_zone", dnsZone)
	_ = d.Set("name", record.Name)
	_ = d.Set("type", record.Type.String())
	_ = d.Set("data", FlattenDomainData(record.Data, record.Type, dnsZone).(string))
	_ = d.Set("ttl", int(record.TTL))
	_ = d.Set("priority", int(record.Priority))
	_ = d.Set("geo_ip", flattenDomainGeoIP(record.GeoIPConfig))
	_ = d.Set("http_service", flattenDomainHTTPService(record.HTTPServiceConfig))
	_ = d.Set("weighted", flattenDomainWeighted(record.WeightedConfig))
	_ = d.Set("view", flattenDomainView(record.ViewConfig))
	_ = d.Set("project_id", projectID)

	if record.Name == "" || record.Name == "@" {
		_ = d.Set("fqdn", dnsZone)
	} else {
		_ = d.Set("fqdn", fmt.Sprintf("%s.%s", record.Name, dnsZone))
	}

	return nil
}
