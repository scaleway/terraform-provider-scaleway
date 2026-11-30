package secret

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	secret "github.com/scaleway/scaleway-sdk-go/api/secret/v1beta1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/locality/regional"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/transport"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/types"
)

const (
	defaultSecretTimeout = 5 * time.Minute
)

var ErrCannotDeleteProtectedSecret = errors.New("cannot delete a protected secret")

// newAPIWithRegion returns a new Secret API and the region for a Create request
func newAPIWithRegion(d *schema.ResourceData, m any) (*secret.API, scw.Region, error) {
	api := secret.NewAPI(meta.ExtractScwClient(m))

	region, err := meta.ExtractRegion(d, m)
	if err != nil {
		return nil, "", err
	}

	return api, region, nil
}

// newAPIWithRegionAndDefault returns a new Secret API and the region for a Create request
func newAPIWithRegionOptionalProjectIDAndDefault(d *schema.ResourceData, m any, defaultRegion scw.Region) (*secret.API, scw.Region, *string, error) {
	api := secret.NewAPI(meta.ExtractScwClient(m))

	region, err := meta.ExtractRegionWithDefault(d, m, defaultRegion)
	if err != nil {
		return nil, "", nil, err
	}

	var projectIDPtr *string

	projectID, _, err := meta.ExtractProjectID(d, m)
	if err == nil {
		projectIDPtr = &projectID
	}

	return api, region, projectIDPtr, nil
}

// newAPIWithRegionAndProjectID returns a new Secret API, with region and projectID
func newAPIWithRegionAndProjectID(d *schema.ResourceData, m any) (*secret.API, scw.Region, *string, error) {
	api := secret.NewAPI(meta.ExtractScwClient(m))

	region, err := meta.ExtractRegion(d, m)
	if err != nil {
		return nil, "", nil, err
	}

	var projectIDPtr *string

	projectID, _, err := meta.ExtractProjectID(d, m)
	if err == nil {
		projectIDPtr = &projectID
	}

	return api, region, projectIDPtr, nil
}

// NewAPIWithRegionAndID returns a Secret API with locality and ID extracted from the state
func NewAPIWithRegionAndID(m any, id string) (*secret.API, scw.Region, string, error) {
	api := secret.NewAPI(meta.ExtractScwClient(m))

	region, id, err := regional.ParseID(id)
	if err != nil {
		return nil, "", "", err
	}

	return api, region, id, nil
}

// NewVersionAPIWithRegionAndID returns a Secret API with locality and Nested ID extracted from the state
func NewVersionAPIWithRegionAndID(m any, id string) (*secret.API, scw.Region, string, string, error) {
	region, id, revision, err := locality.ParseLocalizedNestedID(id)
	if err != nil {
		return nil, "", "", "", err
	}

	api := secret.NewAPI(meta.ExtractScwClient(m))

	return api, scw.Region(region), id, revision, nil
}

// CreateSecretVersion creates a new version of the secret referenced by secretID,
// containing value. secretID can be a UUID or a regional ID (region/UUID); when
// it is a raw UUID, the client default region is used. The secret itself must
// already exist and is not managed by this function: the created version is
// removed when the secret is deleted.
// This function is specifically used from other resources to allow setting
// a sensitive value in a secret instead of in the terraform state.
func CreateSecretVersion(ctx context.Context, m any, secretID string, value string, description string) (*secret.SecretVersion, error) {
	client := meta.ExtractScwClient(m)

	region, id, err := regional.ResolveID(secretID, "", client)
	if err != nil {
		return nil, err
	}

	api := secret.NewAPI(client)

	version, err := transport.RetryOnStatusValue(ctx, transport.IAMPropagation, func(_ context.Context) (*secret.SecretVersion, error) {
		return api.CreateSecretVersion(&secret.CreateSecretVersionRequest{
			Region:      region,
			SecretID:    id,
			Data:        []byte(value),
			Description: &description,
		}, scw.WithContext(ctx))
	})
	if err != nil {
		return nil, fmt.Errorf("error creating a new version of the secret %s: %w", secretID, err)
	}

	return version, nil
}

// updateSecretProtection sets the protected value of a secret to requested one.
func updateSecretProtection(api *secret.API, region scw.Region, secretID string, protected bool) error {
	s, err := api.GetSecret(&secret.GetSecretRequest{
		Region:   region,
		SecretID: secretID,
	})
	if err != nil {
		return err
	}

	if s.Protected == protected {
		return nil
	}

	if protected {
		_, err = api.ProtectSecret(&secret.ProtectSecretRequest{
			Region:   region,
			SecretID: secretID,
		})
		if err != nil {
			return fmt.Errorf("failed to protect secret %s: %w", secretID, err)
		}
	} else {
		_, err = api.UnprotectSecret(&secret.UnprotectSecretRequest{
			Region:   region,
			SecretID: secretID,
		})
		if err != nil {
			return fmt.Errorf("failed to unprotect secret %s: %w", secretID, err)
		}
	}

	return nil
}

func expandEphemeralPolicy(rawSchemaPolicy any) (*secret.EphemeralPolicy, error) {
	rawList := rawSchemaPolicy.([]any)
	if len(rawList) != 1 {
		return nil, fmt.Errorf("expected 1 policy, found %d", len(rawList))
	}

	rawPolicy := rawList[0].(map[string]any)

	ttl, err := types.ExpandDuration(rawPolicy["ttl"])
	if err != nil {
		return nil, fmt.Errorf("error parsing ttl: %w", err)
	}

	policy := &secret.EphemeralPolicy{
		ExpiresOnceAccessed: types.ExpandBoolPtr(rawPolicy["expires_once_accessed"]),
		Action:              secret.EphemeralPolicyAction(rawPolicy["action"].(string)),
	}

	if ttl != nil {
		policy.TimeToLive = scw.NewDurationFromTimeDuration(*ttl)
	}

	return policy, nil
}

func flattenEphemeralPolicy(policy *secret.EphemeralPolicy) []map[string]any {
	if policy == nil {
		return nil
	}

	policyElem := map[string]any{}
	if policy.TimeToLive != nil {
		policyElem["ttl"] = types.FlattenDuration(policy.TimeToLive.ToTimeDuration())
	}

	if policy.ExpiresOnceAccessed != nil {
		policyElem["expires_once_accessed"] = types.FlattenBoolPtr(policy.ExpiresOnceAccessed)
	}

	policyElem["action"] = policy.Action

	return []map[string]any{policyElem}
}

func setSecretState(d *schema.ResourceData, secret *secret.Secret, versions *secret.ListSecretVersionsResponse) {
	_ = d.Set("name", secret.Name)
	_ = d.Set("description", types.FlattenStringPtr(secret.Description))
	_ = d.Set("created_at", types.FlattenTime(secret.CreatedAt))
	_ = d.Set("updated_at", types.FlattenTime(secret.UpdatedAt))
	_ = d.Set("status", secret.Status.String())
	_ = d.Set("region", string(secret.Region))
	_ = d.Set("project_id", secret.ProjectID)
	_ = d.Set("path", secret.Path)
	_ = d.Set("protected", secret.Protected)
	_ = d.Set("ephemeral_policy", flattenEphemeralPolicy(secret.EphemeralPolicy))
	_ = d.Set("type", secret.Type)
	_ = d.Set("key_id", types.FlattenStringPtr(secret.KeyID))
	_ = d.Set("tags", types.FlattenSliceString(secret.Tags))
	_ = d.Set("srn", secret.Srn)

	// versions is not populated for list secret
	if versions != nil {
		versionsList := make([]map[string]any, 0, len(versions.Versions))
		for _, version := range versions.Versions {
			versionsList = append(versionsList, map[string]any{
				"revision":    strconv.Itoa(int(version.Revision)),
				"secret_id":   version.SecretID,
				"status":      version.Status.String(),
				"created_at":  types.FlattenTime(version.CreatedAt),
				"updated_at":  types.FlattenTime(version.UpdatedAt),
				"description": types.FlattenStringPtr(version.Description),
				"latest":      types.FlattenBoolPtr(&version.Latest),
			})
		}

		_ = d.Set("version_count", int(versions.TotalCount))
		_ = d.Set("versions", versionsList)
	}
}

func setVersionState(d *schema.ResourceData, version *secret.SecretVersion) {
	revisionStr := strconv.Itoa(int(version.Revision))
	_ = d.Set("revision", revisionStr)
	_ = d.Set("secret_id", regional.NewIDString(version.Region, version.SecretID))
	_ = d.Set("description", types.FlattenStringPtr(version.Description))
	_ = d.Set("created_at", types.FlattenTime(version.CreatedAt))
	_ = d.Set("updated_at", types.FlattenTime(version.UpdatedAt))
	_ = d.Set("status", version.Status.String())
	_ = d.Set("region", string(version.Region))
	_ = d.Set("srn", version.Srn)
}

func secretVersionUpgradeV1SchemaType() cty.Type {
	return cty.Object(map[string]cty.Type{
		"id":              cty.String,
		"secret_id":       cty.String,
		"data":            cty.String,
		"data_wo_version": cty.Number,
		"description":     cty.String,
		"status":          cty.String,
		"revision":        cty.String,
		"created_at":      cty.String,
		"updated_at":      cty.String,
		"srn":             cty.String,
		"region":          cty.String,
	})
}

// VersionV1SchemaUpgradeFunc migrates a V0 state to V1.
//
// Before the `type` attribute existed, V0 sent the configured value verbatim
// to the API but stored it in state as Base64Encoded(value), which is the
// value itself when it is already a valid base64 string and its base64
// encoding otherwise. That transformation is not invertible, so the
// configured value cannot always be recovered from the stored one.
//
// The upgrader adds `type = "string"` and then best-effort restores `data`
// to the value actually stored in the API, which is the original configured
// value (V0 wrote it verbatim). When that succeeds and the configuration is
// unchanged, the upgrade is transparent and no replacement is planned.
//
// The restore is non-blocking. On any failure it keeps the stored value
// verbatim and logs a warning pointing to the manual state fix; the usual
// one-time replacement then remains a safe fallback, since the recreated
// version is created with the configured value and the API payload is
// unchanged.
func VersionV1SchemaUpgradeFunc(ctx context.Context, rawState map[string]any, m any) (map[string]any, error) {
	rawState["type"] = "string"

	if reason := restoreSecretVersionData(ctx, m, rawState); reason != "" {
		data, _ := rawState["data"].(string)
		id, _ := rawState["id"].(string)

		log.Printf("[WARN] scaleway_secret_version (%s): could not restore the `data` value from the API during the V0->V1 state upgrade (%s; stored value: %q). If a replacement is now planned although your configured value is unchanged, you can avoid it by manually setting the resource's `data` to your configured value in the state (terraform state pull, update `data` and bump `serial`, terraform state push).", id, reason, data)
	}

	return rawState, nil
}

// restoreSecretVersionData best-effort sets the `data` attribute of a V0
// secret version state to the value stored in the API, which equals the
// original configured value. It returns an empty string on success, or a
// human-readable reason when the value could not be restored.
func restoreSecretVersionData(ctx context.Context, m any, rawState map[string]any) string {
	id, _ := rawState["id"].(string)
	if id == "" {
		return "no id in state"
	}

	client := meta.ExtractScwClient(m)

	region, secretID, revision, err := locality.ParseLocalizedNestedID(id)
	if err != nil {
		return fmt.Sprintf("invalid id %q: %s", id, err)
	}

	api := secret.NewAPI(client)

	secretResponse, err := api.GetSecret(&secret.GetSecretRequest{
		Region:   scw.Region(region),
		SecretID: secretID,
	}, scw.WithContext(ctx))
	if err != nil || secretResponse == nil {
		return fmt.Sprintf("failed to get secret: %v", err)
	}

	// Reading the payload would expire an ephemeral version, so skip it when
	// the secret is set to expire once accessed.
	if secretResponse.EphemeralPolicy != nil &&
		secretResponse.EphemeralPolicy.ExpiresOnceAccessed != nil &&
		*secretResponse.EphemeralPolicy.ExpiresOnceAccessed {
		return "secret is ephemeral and expires once accessed"
	}

	res, err := api.AccessSecretVersion(&secret.AccessSecretVersionRequest{
		Region:   scw.Region(region),
		SecretID: secretID,
		Revision: revision,
	}, scw.WithContext(ctx))
	if err != nil || res == nil {
		return fmt.Sprintf("failed to access secret version: %v", err)
	}

	rawState["data"] = string(res.Data)

	return ""
}
