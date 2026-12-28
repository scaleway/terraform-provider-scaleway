package meta_test

import (
	"os"
	"path"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/scaleway/terraform-provider-scaleway/v2/internal/meta"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHasMultipleVariableSources(t *testing.T) {
	ctx := t.Context()

	cfg := &meta.Config{}

	scwConfigigFile := `profiles:
  test:
    access_key: SCWXXXXXXXXXXXXXXXXX
    secret_key: 866F4A9A-D058-4D3C-A39F-86930849CCC0
    default_project_id: 866F4A9A-D058-4D3C-A39F-86930849CCC0
`

	dir := t.TempDir()

	err := os.WriteFile(path.Join(dir, "config.yaml"), []byte(scwConfigigFile), 0o644)
	require.NoError(t, err)

	t.Setenv("SCW_CONFIG_PATH", path.Join(dir, "config.yaml"))
	t.Setenv("SCW_PROFILE", "test")
	t.Setenv("SCW_ACCESS_KEY", "SCWXXXXXXXXXXXXXXXXX")
	t.Setenv("SCW_SECRET_KEY", "866F4A9A-D058-4D3C-A39F-86930849CCC0")
	t.Setenv("SCW_DEFAULT_PROJECT_ID", "866F4A9A-D058-4D3C-A39F-86930849CCC0")

	m, err := meta.NewMeta(ctx, cfg)
	require.NoError(t, err)

	ok, message, err := m.HasMultipleVariableSources()
	require.NoError(t, err)
	assert.True(t, ok)

	expectedMessage := `Variable                   Available sources                                       Currently using
SCW_ACCESS_KEY             Active Profile in config.yaml, Environment variable     Environment variable
SCW_SECRET_KEY             Active Profile in config.yaml, Environment variable     Environment variable
SCW_DEFAULT_PROJECT_ID     Active Profile in config.yaml, Environment variable     Environment variable
`
	assert.Equal(t, expectedMessage, message)
}

func TestLoadProfile_ProviderProfile(t *testing.T) {
	const configFile = `access_key: SCWDEFAULTXXXXXXXXXX
profiles:
  test:
    access_key: SCWTESTXXXXXXXXXXXXX
`

	loaders := map[string]func(t *testing.T, profileName string) (*scw.Profile, error){
		"sdkv2": func(t *testing.T, profileName string) (*scw.Profile, error) {
			t.Helper()

			d := schema.TestResourceDataRaw(t, map[string]*schema.Schema{
				"profile": {Type: schema.TypeString, Optional: true, Description: "Test profile"},
			}, map[string]any{"profile": profileName})
			profile, _, err := meta.LoadProfile(t.Context(), d)

			return profile, err
		},
		"framework": func(t *testing.T, profileName string) (*scw.Profile, error) {
			t.Helper()

			profile, _, err := meta.LoadProfileFromFrameworkConfig(t.Context(), &meta.FrameworkProviderConfig{
				ProfileName: profileName,
			})

			return profile, err
		},
	}

	for name, load := range loaders {
		t.Run(name, func(t *testing.T) {
			configPath := path.Join(t.TempDir(), "config.yaml")
			require.NoError(t, os.WriteFile(configPath, []byte(configFile), 0o600))

			t.Setenv("SCW_CONFIG_PATH", configPath)
			t.Setenv("SCW_PROFILE", "")
			t.Setenv("SCW_ACCESS_KEY", "")
			// An empty variable still overrides the profile: unset it, t.Setenv restores it afterwards.
			require.NoError(t, os.Unsetenv("SCW_ACCESS_KEY"))

			profile, err := load(t, "test")
			require.NoError(t, err)
			require.NotNil(t, profile.AccessKey)
			assert.Equal(t, "SCWTESTXXXXXXXXXXXXX", *profile.AccessKey)

			// A mistyped profile must not fall back to other credentials.
			profile, err = load(t, "tset")
			require.ErrorContains(t, err, "tset")
			assert.Nil(t, profile)

			// Neither must a profile requested without any config file.
			t.Setenv("SCW_CONFIG_PATH", path.Join(t.TempDir(), "missing.yaml"))

			_, err = load(t, "test")
			require.ErrorContains(t, err, "test")
		})
	}
}
