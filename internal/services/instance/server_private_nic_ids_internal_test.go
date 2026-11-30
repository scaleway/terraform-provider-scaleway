package instance

import (
	"testing"

	instanceV2 "github.com/scaleway/scaleway-sdk-go/api/instance/v2alpha1"
	"github.com/scaleway/scaleway-sdk-go/scw"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testPNICA = "11111111-1111-1111-1111-111111111111"
	testPNICB = "22222222-2222-2222-2222-222222222222"
	testPNICC = "33333333-3333-3333-3333-333333333333"
	testSrv   = "99999999-9999-9999-9999-999999999999"
)

func TestExpandServerPrivateNICID(t *testing.T) {
	cases := []struct {
		raw, zone, id string
	}{
		{testPNICA, "", testPNICA},
		{"fr-par-1/" + testPNICA, "fr-par-1", testPNICA},
		{"fr-par-1//" + testPNICA, "fr-par-1", testPNICA},
		{"fr-par-1/" + testSrv + "/" + testPNICA, "fr-par-1", testPNICA},
	}

	for _, c := range cases {
		zone, id := expandServerPrivateNICID(c.raw)
		assert.Equal(t, c.zone, zone, c.raw)
		assert.Equal(t, c.id, id, c.raw)
	}
}

func TestDiffServerPrivateNICIDs(t *testing.T) {
	cases := []struct {
		name               string
		oldIDs, newIDs     []any
		toDetach, toAttach []string
	}{
		{
			name:     "remove middle element only detaches it",
			oldIDs:   []any{"fr-par-1//" + testPNICA, "fr-par-1//" + testPNICB, "fr-par-1//" + testPNICC},
			newIDs:   []any{"fr-par-1//" + testPNICA, "fr-par-1//" + testPNICC},
			toDetach: []string{testPNICB},
		},
		{
			name:   "reorder does nothing",
			oldIDs: []any{testPNICA, testPNICB},
			newIDs: []any{testPNICB, testPNICA},
		},
		{
			name:   "ID format change on the same NIC does nothing",
			oldIDs: []any{"fr-par-1/" + testSrv + "/" + testPNICA},
			newIDs: []any{"fr-par-1//" + testPNICA},
		},
		{
			name:     "swap one element",
			oldIDs:   []any{testPNICA, testPNICB},
			newIDs:   []any{testPNICA, testPNICC},
			toDetach: []string{testPNICB},
			toAttach: []string{testPNICC},
		},
		{
			name:     "from empty keeps the new order",
			oldIDs:   nil,
			newIDs:   []any{testPNICC, testPNICA},
			toAttach: []string{testPNICC, testPNICA},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			toDetach, toAttach := diffServerPrivateNICIDs(c.oldIDs, c.newIDs)
			assert.Equal(t, c.toDetach, toDetach)
			assert.Equal(t, c.toAttach, toAttach)
		})
	}
}

func TestFlattenServerPrivateNICIDs(t *testing.T) {
	raw := []any{"fr-par-1//" + testPNICC, "fr-par-1//" + testPNICA, "fr-par-1//" + testPNICB}
	attached := map[string]struct{}{testPNICA: {}, testPNICC: {}}

	assert.Equal(t, []string{"fr-par-1//" + testPNICC, "fr-par-1//" + testPNICA}, flattenServerPrivateNICIDs(raw, attached))
}

func TestCheckServerPrivateNICProject(t *testing.T) {
	const (
		projectA = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
		projectB = "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb"
	)

	pnic := &instanceV2.PrivateNetworkInterface{ID: testPNICA, ProjectID: projectA}

	require.NoError(t, checkServerPrivateNICProject(pnic, projectA))
	require.NoError(t, checkServerPrivateNICProject(pnic, ""))

	err := checkServerPrivateNICProject(pnic, projectB)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "project_id")
}

func TestValidateServerPrivateNICZones(t *testing.T) {
	require.NoError(t, validateServerPrivateNICZones([]any{testPNICA, "fr-par-1//" + testPNICB}, scw.ZoneFrPar1))
	assert.Error(t, validateServerPrivateNICZones([]any{"fr-par-2//" + testPNICA}, scw.ZoneFrPar1))
}
