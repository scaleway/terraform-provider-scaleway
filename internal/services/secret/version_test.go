package secret_test

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	secretSDK "github.com/scaleway/scaleway-sdk-go/api/secret/v1beta1"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/acctest"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/services/secret"
	secrettestfuncs "github.com/scaleway/terraform-provider-scaleway/v2/internal/services/secret/testfuncs"
)

func TestAccSecretVersion_Basic(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const (
		secretName               = "secretVersionNameBasic"
		secretDescription        = "secret description"
		secretVersionData        = "my_super_secret"
		secretVersionDescription = "secret version description"
	)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             secrettestfuncs.CheckSecretDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%s"
				  description = "%s"
				  tags        = ["devtools", "provider", "terraform"]
				}

				resource "scaleway_secret_version" "v1" {
				  description = "version1"
				  secret_id   = scaleway_secret.main.id
				  data        = "%s"
				}
				`, secretName, secretDescription, secretVersionData),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.v1"),
					resource.TestCheckResourceAttrPair("scaleway_secret_version.v1", "secret_id", "scaleway_secret.main", "id"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "description", "version1"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "data", secretVersionData),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "status", secretSDK.SecretVersionStatusEnabled.String()),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "revision", "1"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.v1", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.v1", "created_at"),
					resource.TestCheckResourceAttrWith("scaleway_secret_version.v1", "srn", acctest.CheckSRN("secret-manager", "versions")),
				),
			},
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%s"
				  description = "%s"
				  tags        = ["devtools", "provider", "terraform"]
				}

				resource "scaleway_secret_version" "v1" {
				  description = "%s"
				  secret_id   = scaleway_secret.main.id
				  data        = "%s"
				}
				`, secretName, secretDescription, secretVersionDescription, secretVersionData),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.v1"),
					resource.TestCheckResourceAttrPair("scaleway_secret_version.v1", "secret_id", "scaleway_secret.main", "id"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "description", secretVersionDescription),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "data", secretVersionData),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "status", secretSDK.SecretVersionStatusEnabled.String()),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "revision", "1"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.v1", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.v1", "created_at"),
				),
			},
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%s"
				  description = "%s"
				  tags        = ["devtools", "provider", "terraform"]
				}

				resource "scaleway_secret_version" "v1" {
				  description = "%s"
				  secret_id   = scaleway_secret.main.id
				  data        = "%s"
				}

				resource "scaleway_secret_version" "v2" {
				  description = "version2"
				  secret_id   = scaleway_secret.main.id
				  data        = "another_secret"
				  depends_on = [scaleway_secret_version.v1]
				}
				`, secretName, secretDescription, secretVersionDescription, secretVersionData),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.v1"),
					resource.TestCheckResourceAttrPair("scaleway_secret_version.v1", "secret_id", "scaleway_secret.main", "id"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "description", secretVersionDescription),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "data", secretVersionData),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "status", secretSDK.SecretVersionStatusEnabled.String()),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "revision", "1"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.v1", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.v1", "created_at"),

					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.v2"),
					resource.TestCheckResourceAttrPair("scaleway_secret_version.v2", "secret_id", "scaleway_secret.main", "id"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v2", "description", "version2"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v2", "data", "another_secret"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v2", "status", secretSDK.SecretVersionStatusEnabled.String()),
					resource.TestCheckResourceAttr("scaleway_secret_version.v2", "revision", "2"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.v2", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.v2", "created_at"),
				),
			},
			{
				ResourceName:            "scaleway_secret_version.v1",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"data"},
			},
		},
	})
}

func TestAccSecretVersion_Type(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	secretName := "secretVersionNameType"
	SecretVersionDataValid := "{\"key\": \"value\"}"
	SecretVersionDataInvalid := "{\"key\": \"value\", \"invalid\": {}}"

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             secrettestfuncs.CheckSecretDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%s"
				  type        = "key_value"
				}

				resource "scaleway_secret_version" "v1" {
				  description = "version1"
				  secret_id   = scaleway_secret.main.id
				  data        = %q
				}
				`, secretName, SecretVersionDataValid),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.v1"),
					resource.TestCheckResourceAttrPair("scaleway_secret_version.v1", "secret_id", "scaleway_secret.main", "id"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "description", "version1"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "data", SecretVersionDataValid),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "status", secretSDK.SecretVersionStatusEnabled.String()),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.v1", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.v1", "created_at"),
				),
			},
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%s"
				  type        = "key_value"
				}

				resource "scaleway_secret_version" "v1" {
				  description = "version1"
				  secret_id   = scaleway_secret.main.id
				  data        = %q
				}
				`, secretName, SecretVersionDataInvalid),
				ExpectError: regexp.MustCompile("data is wrongly formatted"),
			},
		},
	})
}

func TestAccSecretVersion_DataWO(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const (
		secretName                 = "secretVersionNameDataWO"
		secretDescription          = "secret description"
		secretVersionDataWO        = "my_super_secret"
		secretVersionUpdatedDataWO = "my_new_super_secret"
	)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             secrettestfuncs.CheckSecretDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "secretA" {
				  name        = "%[1]s"
				  description = "%[2]s"
				  tags        = ["devtools", "provider", "terraform"]
				}

				resource "scaleway_secret" "secretB" {
				  name        = "%[1]sB"
				  description = "%[2]sB"
				  tags        = ["devtools", "provider", "terraform"]
				}

				resource "scaleway_secret_version" "secretA_version" {
				  description = "%[2]s"
				  secret_id   = scaleway_secret.secretA.id
				  data_wo        = "%[3]s"
				}

				resource "scaleway_secret_version" "secretB_version" {
				  description = "%[2]sB"
				  secret_id   = scaleway_secret.secretB.id
				  data_wo        = "%[3]s"
				}
				`, secretName, secretDescription, secretVersionDataWO),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.secretA_version"),
					resource.TestCheckResourceAttrPair("scaleway_secret_version.secretA_version", "secret_id", "scaleway_secret.secretA", "id"),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretA_version", "description", secretDescription),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretA_version", "revision", "1"),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretA_version", "status", secretSDK.SecretVersionStatusEnabled.String()),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.secretA_version", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.secretA_version", "created_at"),

					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.secretB_version"),
					resource.TestCheckResourceAttrPair("scaleway_secret_version.secretB_version", "secret_id", "scaleway_secret.secretB", "id"),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretB_version", "description", secretDescription+"B"),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretB_version", "revision", "1"),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretB_version", "status", secretSDK.SecretVersionStatusEnabled.String()),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.secretB_version", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.secretB_version", "created_at"),
				),
			},
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "secretA" {
				  name        = "%[1]s"
				  description = "%[2]s"
				  tags        = ["devtools", "provider", "terraform"]
				}

				resource "scaleway_secret" "secretB" {
				  name        = "%[1]sB"
				  description = "%[2]sB"
				  tags        = ["devtools", "provider", "terraform"]
				}

				resource "scaleway_secret_version" "secretA_version" {
				  description = "%[2]s"
				  secret_id   = scaleway_secret.secretA.id
				  data_wo     = "%[3]s"
				}

				resource "scaleway_secret_version" "secretB_version" {
				  description 			= "%[2]sB"
				  secret_id   			= scaleway_secret.secretB.id
				  data_wo     			= "%[3]s"
				  data_wo_version		= 2
				}
				`, secretName, secretDescription, secretVersionUpdatedDataWO),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.secretA_version"),
					resource.TestCheckResourceAttrPair("scaleway_secret_version.secretA_version", "secret_id", "scaleway_secret.secretA", "id"),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretA_version", "description", secretDescription),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretA_version", "revision", "1"),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretA_version", "status", secretSDK.SecretVersionStatusEnabled.String()),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.secretA_version", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.secretA_version", "created_at"),

					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.secretB_version"),
					resource.TestCheckResourceAttrPair("scaleway_secret_version.secretB_version", "secret_id", "scaleway_secret.secretB", "id"),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretB_version", "description", secretDescription+"B"),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretB_version", "revision", "2"),
					resource.TestCheckResourceAttr("scaleway_secret_version.secretB_version", "status", secretSDK.SecretVersionStatusEnabled.String()),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.secretB_version", "updated_at"),
					resource.TestCheckResourceAttrSet("scaleway_secret_version.secretB_version", "created_at"),
					// Ensure data_wo (and data) are not in state
					acctest.CheckAttributeNotInState("scaleway_secret_version.secretA_version", "data_wo"),
					acctest.CheckAttributeNotInState("scaleway_secret_version.secretB_version", "data_wo"),
					acctest.CheckAttributeNotInState("scaleway_secret_version.secretB_version", "data"),
				),
			},
		},
	})
}

func TestAccSecretVersion_DataError(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const (
		secretName        = "secretVersionNameDataWO"
		secretDescription = "secret description"
	)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             secrettestfuncs.CheckSecretDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%s"
				  description = "%s"
				}

				resource "scaleway_secret_version" "v1" {
				  secret_id   = scaleway_secret.main.id
				}
				`, secretName, secretDescription),
				ExpectError: regexp.MustCompile("one of `data,data_wo` must be specified"),
			},
		},
	})
}

func TestAccSecretVersion_DataEmpty(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const (
		secretName        = "secretVersionNameDataEmpty"
		secretDescription = "secret description"
	)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             secrettestfuncs.CheckSecretDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%[1]s"
				  description = "%[2]s"
				}

				resource "scaleway_secret_version" "v1" {
				  secret_id = scaleway_secret.main.id
				  data      = ""
				}
				`, secretName, secretDescription),
				ExpectError: regexp.MustCompile(`expected "data" to not be an empty string`),
			},
		},
	})
}

func TestAccSecretVersion_TypeInvalidBase64(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const (
		secretName        = "secretVersionNameTypeInvalidBase64"
		secretDescription = "secret description"
	)
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             secrettestfuncs.CheckSecretDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%[1]s"
				  description = "%[2]s"
				}

				resource "scaleway_secret_version" "v1" {
				  secret_id = scaleway_secret.main.id
				  data      = "this is not base64"
				  type      = "base64"
				}
				`, secretName, secretDescription),
				ExpectError: regexp.MustCompile("data must be a valid base64-encoded string when `type` is set to \"base64\""),
			},
		},
	})
}

func TestAccSecretVersion_TypeBase64UnknownAtPlan(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const (
		secretName        = "secretVersionNameTypeBase64UnknownAtPlan"
		secretDescription = "secret description"
	)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             secrettestfuncs.CheckSecretDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%[1]s"
				  description = "%[2]s"
				  tags        = ["devtools", "provider", "terraform"]
				}

				resource "scaleway_secret_version" "v1" {
				  description = "version1"
				  secret_id   = scaleway_secret.main.id
				  data        = base64encode(scaleway_secret.main.id)
				  type        = "base64"
				}

				data "scaleway_secret_version" "readback" {
				  secret_id = scaleway_secret.main.id
				  revision  = "1"
				  type      = "string"
				  depends_on = [scaleway_secret_version.v1]
				}

				resource "terraform_data" "expected_v1_data" {
				  input = base64encode(data.scaleway_secret_version.readback.data)
				}
			`, secretName, secretDescription),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.v1"),
					resource.TestCheckResourceAttrPair("scaleway_secret_version.v1", "secret_id", "scaleway_secret.main", "id"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "type", "base64"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "revision", "1"),
					resource.TestCheckResourceAttrPair("data.scaleway_secret_version.readback", "data", "scaleway_secret.main", "id"),
					resource.TestCheckResourceAttrPair("scaleway_secret.main", "id", "data.scaleway_secret_version.readback", "data"),
				),
			},
		},
	})
}

func TestAccSecretVersion_DataType(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const (
		secretName        = "secretVersionNameDataType"
		secretDescription = "secret description"
		secretPayload     = "base64_payload_value"
	)

	b64Payload := base64.StdEncoding.EncodeToString([]byte(secretPayload))

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             secrettestfuncs.CheckSecretDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%s"
				  description = "%s"
				}

				resource "scaleway_secret_version" "v1" {
				  description = "version1"
				  secret_id   = scaleway_secret.main.id
				  data        = %q
				  type        = "base64"
				}

				data "scaleway_secret_version" "v1" {
				  secret_id  = scaleway_secret.main.id
				  revision   = 1
				  depends_on = [scaleway_secret_version.v1]
				}
				`, secretName, secretDescription, b64Payload),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.v1"),
					// The stored payload must equal the raw (decoded) bytes: reading it back
					// as base64 (the data source default) must reproduce the original string.
					resource.TestCheckResourceAttr("data.scaleway_secret_version.v1", "data", b64Payload),
				),
			},
		},
	})
}

func TestAccSecretVersion_DataTypeUpdate(t *testing.T) {
	tt := acctest.NewTestTools(t)
	defer tt.Cleanup()

	const (
		secretName        = "secretVersionNameDataTypeUpdate"
		secretDescription = "secret description"
		plainDataV1       = "plain_secret_v1"
		plainDataV2       = "plain_secret_v2"
	)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: tt.ProviderFactories,
		CheckDestroy:             secrettestfuncs.CheckSecretDestroy(tt),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%[1]s"
				  description = "%[2]s"
				}

				resource "scaleway_secret_version" "v1" {
				  description = "version1"
				  secret_id   = scaleway_secret.main.id
				  data        = "%[3]s"
				  type        = "string"
				}

				data "scaleway_secret_version" "check" {
				  secret_id  = scaleway_secret.main.id
				  revision   = scaleway_secret_version.v1.revision
				  type       = "string"
				  depends_on = [scaleway_secret_version.v1]
				}
				`, secretName, secretDescription, plainDataV1),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.v1"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "data", plainDataV1),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "type", "string"),
					resource.TestCheckResourceAttr("data.scaleway_secret_version.check", "data", plainDataV1),
				),
			},
			{
				Config: fmt.Sprintf(`
				resource "scaleway_secret" "main" {
				  name        = "%[1]s"
				  description = "%[2]s"
				}

				resource "scaleway_secret_version" "v1" {
				  description = "version1"
				  secret_id   = scaleway_secret.main.id
				  data        = "%[3]s"
				  type        = "base64"
				}

				data "scaleway_secret_version" "check" {
				  secret_id  = scaleway_secret.main.id
				  revision   = scaleway_secret_version.v1.revision
				  type       = "string"
				  depends_on = [scaleway_secret_version.v1]
				}
				`, secretName, secretDescription, base64.StdEncoding.EncodeToString([]byte(plainDataV2))),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckSecretVersionExists(tt, "scaleway_secret_version.v1"),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "data", base64.StdEncoding.EncodeToString([]byte(plainDataV2))),
					resource.TestCheckResourceAttr("scaleway_secret_version.v1", "type", "base64"),
					resource.TestCheckResourceAttr("data.scaleway_secret_version.check", "data", plainDataV2),
				),
			},
		},
	})
}

func testAccCheckSecretVersionExists(tt *acctest.TestTools, n string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[n]
		if !ok {
			return fmt.Errorf("resource not found: %s", n)
		}

		api, region, id, revision, err := secret.NewVersionAPIWithRegionAndID(tt.Meta, rs.Primary.ID)
		if err != nil {
			return err
		}

		_, err = api.GetSecretVersion(&secretSDK.GetSecretVersionRequest{
			SecretID: id,
			Region:   region,
			Revision: revision,
		})
		if err != nil {
			return err
		}

		return nil
	}
}
