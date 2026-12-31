package domain

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	domain "github.com/scaleway/scaleway-sdk-go/api/domain/v2beta1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/dsf"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/httperrors"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/identity"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/account"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/verify"
)

//go:embed descriptions/domain_registration_resource.md
var registrationResourceDescription string

func ResourceRegistration() *schema.Resource {
	return &schema.Resource{
		Description:   registrationResourceDescription,
		CreateContext: resourceRegistrationCreate,
		ReadContext:   resourceRegistrationsRead,
		UpdateContext: resourceRegistrationUpdate,
		DeleteContext: resourceRegistrationDelete,
		Timeouts: &schema.ResourceTimeout{
			Create:  schema.DefaultTimeout(defaultDomainRegistrationTimeout),
			Read:    schema.DefaultTimeout(defaultDomainRegistrationTimeout),
			Update:  schema.DefaultTimeout(defaultDomainRegistrationTimeout),
			Delete:  schema.DefaultTimeout(defaultDomainRegistrationTimeout),
			Default: schema.DefaultTimeout(defaultDomainRegistrationTimeout),
		},
		Importer: &schema.ResourceImporter{
			StateContext: resourceRegistrationImport,
		},
		SchemaVersion: 0,
		SchemaFunc:    registrationSchema,
		Identity:      registrationIdentity(),
	}
}

func registrationIdentity() *schema.ResourceIdentity {
	return identity.WrapSchemaMap(map[string]*schema.Schema{
		// project_id is optional for import: the domain name is globally unique and the
		// project is resolved from the API, so it does not need to be provided.
		"project_id": {
			Type:              schema.TypeString,
			Description:       "The ID of the project (UUID format)",
			OptionalForImport: true,
		},
		"domain_name": {
			Type:              schema.TypeString,
			Description:       "The primary domain name of the registration",
			RequiredForImport: true,
		},
		// task_id is kept in the identity schema for backward compatibility with
		// states created before the domain_name identity. Existing states still
		// decode their stored task_id, and legacy imports by task ID keep working.
		"task_id": {
			Type:              schema.TypeString,
			Description:       "Legacy task ID of the registration, kept for backward compatibility",
			OptionalForImport: true,
		},
	})
}

// resourceRegistrationImport supports importing by ID string (domain.tld, a.com,b.com
// or a task ID, with an optional legacy projectID/ prefix) and by resource identity
// (domain_name, or the legacy task_id).
func resourceRegistrationImport(_ context.Context, d *schema.ResourceData, _ any) ([]*schema.ResourceData, error) {
	if d.Id() != "" {
		return []*schema.ResourceData{d}, nil
	}

	ident, err := d.Identity()
	if err != nil {
		return nil, fmt.Errorf("error getting identity: %w", err)
	}

	domainName, _ := ident.Get("domain_name").(string)
	taskID, _ := ident.Get("task_id").(string)

	switch {
	case domainName != "":
		d.SetId(domainName)
	case taskID != "":
		d.SetId(taskID)
	default:
		return nil, errors.New("import requires either domain_name or task_id in the resource identity")
	}

	return []*schema.ResourceData{d}, nil
}

func registrationSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"domain_names": {
			Type:        schema.TypeList,
			Required:    true,
			Elem:        &schema.Schema{Type: schema.TypeString},
			Description: "List of domain names to be managed.",
		},
		"duration_in_years": {
			Type:        schema.TypeInt,
			Description: "Duration of the registration period in years.",
			Optional:    true,
			Default:     1,
		},
		"owner_contact_id": {
			Type:     schema.TypeString,
			Optional: true,
			Computed: true,
			ExactlyOneOf: []string{
				"owner_contact_id",
				"owner_contact",
			},
			Description: "ID of the owner contact. Either `owner_contact_id` or `owner_contact` must be provided.",
		},
		"owner_contact": {
			Type:     schema.TypeList,
			Optional: true,
			Computed: true,
			MaxItems: 1,
			ExactlyOneOf: []string{
				"owner_contact_id",
				"owner_contact",
			},
			Elem: &schema.Resource{
				Schema: contactSchema(),
			},
			Description: "Details of the owner contact. Either `owner_contact_id` or `owner_contact` must be provided.",
		},
		"administrative_contact": {
			Type:     schema.TypeList,
			Computed: true,
			Elem: &schema.Resource{
				Schema: contactSchema(),
			},
			Description: "Details of the administrative contact (read-only, set by the API).",
		},
		"technical_contact": {
			Type:     schema.TypeList,
			Computed: true,
			Elem: &schema.Resource{
				Schema: contactSchema(),
			},
			Description: "Details of the technical contact (read-only, set by the API).",
		},
		"auto_renew": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     false,
			Description: "Enable or disable auto-renewal of the domain.",
		},
		"dnssec": {
			Type:        schema.TypeBool,
			Optional:    true,
			Default:     false,
			Description: "Enable or disable dnssec for the domain.",
		},
		"ds_record": {
			Type:     schema.TypeList,
			Computed: true,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"key_id": {
						Type:        schema.TypeInt,
						Computed:    true,
						Description: "The identifier for the dnssec key.",
					},
					"algorithm": {
						Type:        schema.TypeString,
						Computed:    true,
						Description: "The algorithm used for dnssec (e.g., rsasha256, ecdsap256sha256).",
					},
					"digest": {
						Type:     schema.TypeList,
						Computed: true,
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"type": {
									Type:        schema.TypeString,
									Computed:    true,
									Description: "The digest type for the DS record (e.g., sha_1, sha_256, gost_r_34_11_94, sha_384).",
								},
								"digest": {
									Type:        schema.TypeString,
									Computed:    true,
									Description: "The digest value.",
								},
								"public_key": {
									Type:     schema.TypeList,
									Computed: true,
									Elem: &schema.Resource{
										Schema: map[string]*schema.Schema{
											"key": {
												Type:        schema.TypeString,
												Required:    true,
												Description: "The public key value.",
											},
										},
									},
									Description: "The public key associated with the digest.",
								},
							},
						},
						Description: "Details about the digest.",
					},
					"public_key": {
						Type:     schema.TypeList,
						Computed: true,
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"key": {
									Type:        schema.TypeString,
									Required:    true,
									Description: "The public key value.",
								},
							},
						},
						Description: "Public key associated with the dnssec record.",
					},
				},
			},
			Description: "dnssec DS record configuration.",
		},
		"project_id": account.ProjectIDSchema(),

		"task_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "ID of the task that created the domain.",
		},
		"srn": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The Scaleway Resource Name (SRN) of the primary domain.",
		},
	}
}

func contactSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"legal_form": {
			Type:             schema.TypeString,
			Required:         true,
			ValidateDiagFunc: verify.ValidateEnum[domain.ContactLegalForm](),
			Description:      "Legal form of the contact (individual, corporate, association, or other). Not the SIDN .nl legal form — use extension_nl.legal_form for that.",
		},
		"firstname": {
			Type:             schema.TypeString,
			Required:         true,
			DiffSuppressFunc: dsf.IgnoreCase,
			Description:      "First name of the contact.",
		},
		"lastname": {
			Type:             schema.TypeString,
			Required:         true,
			DiffSuppressFunc: dsf.IgnoreCase,
			Description:      "Last name of the contact.",
		},
		"company_name": {
			Type:             schema.TypeString,
			Optional:         true,
			DiffSuppressFunc: dsf.IgnoreCase,
			Description:      "Name of the company associated with the contact (if applicable).",
		},
		"email": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Primary email address of the contact.",
		},
		"email_alt": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Alternative email address for the contact.",
		},
		"phone_number": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Primary phone number of the contact.",
		},
		"fax_number": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "Fax number for the contact (if available).",
		},
		"address_line_1": {
			Type:             schema.TypeString,
			Required:         true,
			DiffSuppressFunc: dsf.IgnoreCase,
			Description:      "Primary address line for the contact.",
		},
		"address_line_2": {
			Type:             schema.TypeString,
			Optional:         true,
			DiffSuppressFunc: dsf.IgnoreCase,
			Description:      "Secondary address line for the contact (optional).",
		},
		"zip": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "Postal code of the contact's address.",
		},
		"city": {
			Type:             schema.TypeString,
			Required:         true,
			DiffSuppressFunc: dsf.IgnoreCase,
			Description:      "City of the contact's address.",
		},
		"country": {
			Type:             schema.TypeString,
			Required:         true,
			DiffSuppressFunc: dsf.IgnoreCase,
			Description:      "Country code of the contact's address (ISO format).",
		},
		"vat_identification_code": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "VAT identification code of the contact, if applicable.",
		},
		"company_identification_code": {
			Type:        schema.TypeString,
			Optional:    true,
			Computed:    true,
			Description: "Company identification code (e.g., SIREN/SIRET in France) for the contact.",
		},
		"lang": {
			Type:             schema.TypeString,
			Optional:         true,
			Computed:         true,
			DiffSuppressFunc: dsf.IgnoreCase,
			Description:      "Preferred language of the contact (e.g., 'en_US', 'fr_FR').",
		},
		"resale": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Indicates if the contact is used for resale purposes.",
		},
		"extension_fr": {
			Type:     schema.TypeList,
			Optional: true,
			Computed: true,
			MaxItems: 1,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"mode": {
						Type:             schema.TypeString,
						Optional:         true,
						ValidateDiagFunc: verify.ValidateEnum[domain.ContactExtensionFRMode](),
						Description:      "Mode of the French extension (e.g., 'individual', 'duns', 'association', etc.).",
					},
					"individual_info": {
						Type:     schema.TypeList,
						Optional: true,
						MaxItems: 1,
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"whois_opt_in": {
									Type:        schema.TypeBool,
									Optional:    true,
									Description: "Whether the individual contact has opted into WHOIS publishing.",
								},
							},
						},
						Description: "Information about the individual registration for French domains.",
					},
					"duns_info": {
						Type:     schema.TypeList,
						Optional: true,
						MaxItems: 1,
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"duns_id": {
									Type:        schema.TypeString,
									Optional:    true,
									Description: "DUNS ID associated with the domain owner (for French domains).",
								},
								"local_id": {
									Type:        schema.TypeString,
									Optional:    true,
									Description: "Local identifier of the domain owner (for French domains).",
								},
							},
						},
						Description: "DUNS information for the domain owner (specific to French domains).",
					},
					"association_info": {
						Type:     schema.TypeList,
						Optional: true,
						MaxItems: 1,
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"publication_jo": {
									Type:        schema.TypeString,
									Optional:    true,
									Description: "Publication date in the Official Journal (RFC3339 format) for association information.",
								},
								"publication_jo_page": {
									Type:        schema.TypeInt,
									Optional:    true,
									Description: "Page number of the publication in the Official Journal for association information.",
								},
							},
						},
						Description: "Association-specific information for the domain (French extension).",
					},
					"trademark_info": {
						Type:     schema.TypeList,
						Optional: true,
						MaxItems: 1,
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"trademark_inpi": {
									Type:        schema.TypeString,
									Optional:    true,
									Description: "Trademark information from INPI (French extension).",
								},
							},
						},
						Description: "Trademark-related information for the domain (French extension).",
					},
					"code_auth_afnic_info": {
						Type:     schema.TypeList,
						Optional: true,
						MaxItems: 1,
						Elem: &schema.Resource{
							Schema: map[string]*schema.Schema{
								"code_auth_afnic": {
									Type:        schema.TypeString,
									Optional:    true,
									Description: "AFNIC authorization code for the contact (specific to French domains).",
									Sensitive:   true,
								},
							},
						},
						Description: "AFNIC authorization information for the contact (French extension).",
					},
				},
			},
			Description: "Details specific to French domain extensions.",
		},
		"extension_eu": {
			Type:     schema.TypeList,
			Optional: true,
			Computed: true,
			MaxItems: 1,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"european_citizenship": {
						Type:        schema.TypeString,
						Optional:    true,
						Description: "Indicates the European citizenship of the contact.",
					},
				},
			},
			Description: "Details specific to European domain extensions.",
		},
		"whois_opt_in": {
			Type:        schema.TypeBool,
			Optional:    true,
			Description: "Indicates whether the contact has opted into WHOIS publishing.",
		},
		"state": {
			Type:        schema.TypeString,
			Optional:    true,
			Description: "State or region of the contact.",
		},
		"extension_nl": {
			Type:     schema.TypeList,
			Optional: true,
			Computed: true,
			MaxItems: 1,
			Elem: &schema.Resource{
				Schema: map[string]*schema.Schema{
					"legal_form": {
						Type:             schema.TypeString,
						Optional:         true,
						ValidateDiagFunc: verify.ValidateEnum[domain.ContactExtensionNLLegalForm](),
						Description:      "SIDN legal form for .nl domains (e.g. limited_company, natural_person). Distinct from the contact-level legal_form.",
					},
					"legal_form_registration_number": {
						Type:        schema.TypeString,
						Optional:    true,
						Description: "KvK (Chamber of Commerce) or other registry registration number for the SIDN legal form.",
					},
				},
			},
			Description: "SIDN-specific details for Dutch (.nl) domain registrations.",
		},
	}
}

func resourceRegistrationCreate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	registrarAPI := NewRegistrarDomainAPI(m)

	projectID, _, err := meta.ExtractProjectID(d, m)
	if err != nil {
		return diag.FromErr(err)
	}

	domainNames := make([]string, 0, len(d.Get("domain_names").([]any)))
	for _, v := range d.Get("domain_names").([]any) {
		domainNames = append(domainNames, v.(string))
	}

	durationInYears := uint32(d.Get("duration_in_years").(int))

	buyDomainsRequest := &domain.RegistrarAPIBuyDomainsRequest{
		Domains:         domainNames,
		DurationInYears: durationInYears,
		ProjectID:       projectID,
	}

	ownerContactID := d.Get("owner_contact_id").(string)

	if ownerContactID != "" {
		buyDomainsRequest.OwnerContactID = &ownerContactID
	} else if ownerContacts, ok := d.GetOk("owner_contact"); ok {
		contacts := ownerContacts.([]any)
		if len(contacts) > 0 {
			buyDomainsRequest.OwnerContact = ExpandNewContact(contacts[0].(map[string]any))
		}
	}

	resp, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.OrderResponse, error) {
		return registrarAPI.BuyDomains(buyDomainsRequest, scw.WithContext(ctx))
	})
	if err != nil {
		return diag.FromErr(err)
	}

	for _, domainName := range domainNames {
		_, err = waitForDomainsRegistration(ctx, registrarAPI, domainName, d.Timeout(schema.TimeoutCreate))
		if err != nil {
			return diag.FromErr(err)
		}
	}

	newDnssec := d.Get("dnssec").(bool)

	if newDnssec {
		for _, domainName := range domainNames {
			err = transport.RetryOnStatus(ctx, transport.IAMPropagation, func(ctx context.Context) error {
				_, err := registrarAPI.EnableDomainDNSSEC(&domain.RegistrarAPIEnableDomainDNSSECRequest{
					Domain: domainName,
				}, scw.WithContext(ctx))

				return err
			})
			if err != nil {
				return diag.FromErr(err)
			}

			_, err = waitForDNSSECStatus(ctx, registrarAPI, domainName, d.Timeout(schema.TimeoutCreate))
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	apiProjectID := resp.ProjectID
	if apiProjectID == "" {
		apiProjectID = projectID
	}

	_ = d.Set("task_id", resp.TaskID)

	if err := setRegistrationIdentity(d, apiProjectID, domainNames); err != nil {
		return diag.FromErr(err)
	}

	return resourceRegistrationsRead(ctx, d, m)
}

func resourceRegistrationsRead(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	diags := readRegistrationIntoState(ctx, d, m)
	if diags.HasError() {
		return diags
	}

	if d.Id() == "" {
		return diags
	}

	projectID := d.Get("project_id").(string)

	var domainNames []string

	for _, v := range d.Get("domain_names").([]any) {
		if s, ok := v.(string); ok && s != "" {
			domainNames = append(domainNames, s)
		}
	}

	if err := setRegistrationIdentity(d, projectID, domainNames); err != nil {
		return diag.FromErr(err)
	}

	return diags
}

// readRegistrationIntoState fetches the registration state from the API and populates the schema.
func readRegistrationIntoState(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	registrarAPI := NewRegistrarDomainAPI(m)
	id := d.Id()

	domainNames, err := ExtractDomainsFromTaskID(ctx, id, registrarAPI)
	if err != nil {
		// Task purged from ListTasks — fall back to domain_names already in state.
		rawNames := d.Get("domain_names").([]any)
		for _, v := range rawNames {
			if s, ok := v.(string); ok && s != "" {
				domainNames = append(domainNames, s)
			}
		}

		if len(domainNames) == 0 {
			return diag.FromErr(err)
		}
	}

	if len(domainNames) == 0 {
		d.SetId("")

		return nil
	}

	firstDomain := domainNames[0]

	firstResp, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.Domain, error) {
		return registrarAPI.GetDomain(&domain.RegistrarAPIGetDomainRequest{
			Domain: firstDomain,
		}, scw.WithContext(ctx))
	})
	if err != nil {
		if httperrors.Is404(err) {
			d.SetId("")

			return nil
		}

		return diag.FromErr(err)
	}

	var computedOwnerContactID string
	if firstResp.OwnerContact != nil {
		computedOwnerContactID = firstResp.OwnerContact.ID
	}

	computedOwnerContact := flattenContact(firstResp.OwnerContact)
	computedAdministrativeContact := flattenContact(firstResp.AdministrativeContact)
	computedTechnicalContact := flattenContact(firstResp.TechnicalContact)

	computedAutoRenew := firstResp.AutoRenewStatus == domain.DomainFeatureStatusEnabled

	var computedDnssec bool

	var computedDSRecord []any

	if firstResp.Dnssec != nil {
		computedDnssec = firstResp.Dnssec.Status == domain.DomainFeatureStatusEnabled
		computedDSRecord = FlattenDSRecord(firstResp.Dnssec.DsRecords)
	} else {
		computedDSRecord = []any{}
	}

	err = d.Set("domain_names", domainNames)
	if err != nil {
		return diag.FromErr(err)
	}

	err = d.Set("owner_contact_id", computedOwnerContactID)
	if err != nil {
		return diag.FromErr(err)
	}

	err = d.Set("owner_contact", computedOwnerContact)
	if err != nil {
		return diag.FromErr(err)
	}

	err = d.Set("administrative_contact", computedAdministrativeContact)
	if err != nil {
		return diag.FromErr(err)
	}

	err = d.Set("technical_contact", computedTechnicalContact)
	if err != nil {
		return diag.FromErr(err)
	}

	err = d.Set("auto_renew", computedAutoRenew)
	if err != nil {
		return diag.FromErr(err)
	}

	err = d.Set("dnssec", computedDnssec)
	if err != nil {
		return diag.FromErr(err)
	}

	err = d.Set("ds_record", computedDSRecord)
	if err != nil {
		return diag.FromErr(err)
	}

	_ = d.Set("srn", firstResp.Srn)
	// project_id is resolved from the API response; the import ID no longer carries it.
	// A legacy "projectID/..." prefix is still tolerated as a fallback.
	projectID := firstResp.ProjectID
	if projectID == "" {
		if legacyProjectID, _, ok := strings.Cut(id, "/"); ok {
			projectID = legacyProjectID
		}
	}

	err = d.Set("project_id", projectID)
	if err != nil {
		return diag.FromErr(err)
	}

	// When the ID segment is a task UUID (no dot), preserve it as task_id.
	// In domain format, look up the task when task_id is missing so import by
	// domain name converges with create (task_id set when the task still exists).
	idSegment := id
	if _, after, ok := strings.CutLast(id, "/"); ok {
		idSegment = after
	}

	switch {
	case idSegment != "" && !strings.Contains(idSegment, "."):
		err = d.Set("task_id", idSegment)
		if err != nil {
			return diag.FromErr(err)
		}
	case d.Get("task_id").(string) == "":
		// Do not filter by project_id: domain names are globally unique and a
		// project filter would change the ListTasks query shape (breaks VCR and
		// is unnecessary for this lookup).
		task, findErr := FindTaskByDomain(ctx, registrarAPI, firstDomain, nil)
		if findErr != nil {
			return diag.FromErr(findErr)
		}

		if task.ID != "" {
			err = d.Set("task_id", task.ID)
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	// The stable resource ID stores all domain names comma-separated so multi-domain
	// registrations survive refresh without losing any domain name. The project ID is
	// no longer part of the ID since the domain name is globally unique.
	d.SetId(strings.Join(domainNames, ","))

	return nil
}

func resourceRegistrationUpdate(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	registrarAPI := NewRegistrarDomainAPI(m)
	id := d.Id()

	domainNames, err := ExtractDomainsFromTaskID(ctx, id, registrarAPI)
	if err != nil {
		// Task purged from ListTasks — fall back to domain_names already in state
		// (same path as Read/Delete for archived registration tasks).
		domainNames = registrationDomainNamesFromState(d)
		if len(domainNames) == 0 {
			return diag.FromErr(err)
		}
	}

	if len(domainNames) == 0 {
		d.SetId("")

		return nil
	}

	if d.HasChange("auto_renew") {
		newAutoRenew := d.Get("auto_renew").(bool)

		for _, domainName := range domainNames {
			domainResp, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.Domain, error) {
				return registrarAPI.GetDomain(&domain.RegistrarAPIGetDomainRequest{
					Domain: domainName,
				}, scw.WithContext(ctx))
			})
			if err != nil {
				return diag.FromErr(err)
			}

			if newAutoRenew {
				if domainResp.AutoRenewStatus != domain.DomainFeatureStatusEnabled &&
					domainResp.AutoRenewStatus != domain.DomainFeatureStatusEnabling {
					_, err = transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.Domain, error) {
						return registrarAPI.EnableDomainAutoRenew(&domain.RegistrarAPIEnableDomainAutoRenewRequest{
							Domain: domainName,
						}, scw.WithContext(ctx))
					})
					if err != nil {
						return diag.FromErr(err)
					}
				}
			} else {
				if domainResp.AutoRenewStatus == domain.DomainFeatureStatusEnabled ||
					domainResp.AutoRenewStatus == domain.DomainFeatureStatusEnabling {
					_, err = transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.Domain, error) {
						return registrarAPI.DisableDomainAutoRenew(&domain.RegistrarAPIDisableDomainAutoRenewRequest{
							Domain: domainName,
						}, scw.WithContext(ctx))
					})
					if err != nil {
						return diag.FromErr(err)
					}
				}
			}

			_, err = waitForAutoRenewStatus(ctx, registrarAPI, domainName, d.Timeout(schema.TimeoutUpdate))
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	if d.HasChange("dnssec") {
		newDnssec := d.Get("dnssec").(bool)

		for _, domainName := range domainNames {
			domainResp, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.Domain, error) {
				return registrarAPI.GetDomain(&domain.RegistrarAPIGetDomainRequest{
					Domain: domainName,
				}, scw.WithContext(ctx))
			})
			if err != nil {
				return diag.FromErr(err)
			}

			if newDnssec {
				_, err = transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.Domain, error) {
					return registrarAPI.EnableDomainDNSSEC(&domain.RegistrarAPIEnableDomainDNSSECRequest{
						Domain: domainName,
					}, scw.WithContext(ctx))
				})
				if err != nil {
					return diag.FromErr(err)
				}
			} else if domainResp.Dnssec != nil &&
				domainResp.Dnssec.Status == domain.DomainFeatureStatusEnabled {
				_, err = transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.Domain, error) {
					return registrarAPI.DisableDomainDNSSEC(&domain.RegistrarAPIDisableDomainDNSSECRequest{
						Domain: domainName,
					}, scw.WithContext(ctx))
				})
				if err != nil {
					return diag.FromErr(err)
				}
			}

			_, err = waitForDNSSECStatus(ctx, registrarAPI, domainName, d.Timeout(schema.TimeoutUpdate))
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	if d.HasChanges("owner_contact_id", "owner_contact") {
		// Changing the registrant (owner) requires a domain trade, which is a sensitive
		// ownership-transfer operation that may involve payment or legal validation.
		// This must be done via the Scaleway console or API, then followed by
		// `terraform apply -refresh-only` to sync the state.
		return diag.Diagnostics{{
			Severity: diag.Error,
			Summary:  "owner_contact cannot be changed via Terraform",
			Detail:   "Changing the registrant contact requires a domain trade (TradeDomain). Please update the owner contact via the Scaleway console or API, then run `terraform apply -refresh-only` to sync the Terraform state.",
		}}
	}

	return resourceRegistrationsRead(ctx, d, m)
}

func resourceRegistrationDelete(ctx context.Context, d *schema.ResourceData, m any) diag.Diagnostics {
	registrarAPI := NewRegistrarDomainAPI(m)

	domainNames := registrationDomainNamesFromState(d)
	if len(domainNames) == 0 {
		var err error

		domainNames, err = ExtractDomainsFromTaskID(ctx, d.Id(), registrarAPI)
		if err != nil {
			return diag.FromErr(err)
		}
	}

	for _, domainName := range domainNames {
		domainResp, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.Domain, error) {
			return registrarAPI.GetDomain(&domain.RegistrarAPIGetDomainRequest{
				Domain: domainName,
			}, scw.WithContext(ctx))
		})
		if err != nil {
			if httperrors.Is404(err) {
				continue
			}

			return diag.FromErr(err)
		}

		if domainResp.AutoRenewStatus == domain.DomainFeatureStatusEnabled ||
			domainResp.AutoRenewStatus == domain.DomainFeatureStatusEnabling {
			_, err = transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(ctx context.Context) (*domain.Domain, error) {
				return registrarAPI.DisableDomainAutoRenew(&domain.RegistrarAPIDisableDomainAutoRenewRequest{
					Domain: domainName,
				}, scw.WithContext(ctx))
			})
			if err != nil {
				return diag.FromErr(err)
			}
		}
	}

	d.SetId("")

	return nil
}

func registrationDomainNamesFromState(d *schema.ResourceData) []string {
	rawNames := d.Get("domain_names").([]any)

	var domainNames []string

	for _, v := range rawNames {
		if s, ok := v.(string); ok && s != "" {
			domainNames = append(domainNames, s)
		}
	}

	return domainNames
}

// setRegistrationIdentity sets the resource identity using the first domain name (stable, globally unique)
// and stores all domain names comma-separated in d.SetId() so multi-domain registrations survive refresh.
// The project ID is recorded in the identity but is not part of the resource ID.
func setRegistrationIdentity(d *schema.ResourceData, projectID string, domainNames []string) error {
	if len(domainNames) == 0 {
		return errors.New("cannot set registration identity: no domain names provided")
	}

	ident, err := d.Identity()
	if err != nil {
		return err
	}

	if err := ident.Set("project_id", projectID); err != nil {
		return err
	}

	if err := ident.Set("domain_name", domainNames[0]); err != nil {
		return err
	}

	// Preserve the task ID in the identity for backward compatibility. It may be
	// empty when the registration was imported by domain name and the task was
	// already archived.
	if err := ident.Set("task_id", d.Get("task_id").(string)); err != nil {
		return err
	}

	d.SetId(strings.Join(domainNames, ","))

	return nil
}
