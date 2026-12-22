package main

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/soroworks/soroprobe/internal/config"
	"github.com/soroworks/soroprobe/internal/probe"
	"github.com/soroworks/soroprobe/internal/stellar"
	"github.com/soroworks/soroprobe/internal/stellar/stellartest"
)

// runWithoutProber executes args with a prober factory that fails the test if
// it is ever called, proving an invalid flag is rejected before any simulation.
func runWithoutProber(t *testing.T, args ...string) error {
	t.Helper()

	t.Chdir(t.TempDir())

	cmd, opts := newRootCmd()
	opts.newProber = func(config.Config) (*probe.Prober, func(), error) {
		t.Fatal("prober built before flag validation")
		return nil, nil, nil
	}

	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs(args)

	return cmd.Execute()
}

// testEnvelope builds a single-invocation envelope for the tests below.
func testEnvelope(t *testing.T) string {
	t.Helper()

	addr, err := stellar.ParseContractID(stellartest.SACContract)
	require.NoError(t, err)

	b64, err := stellar.BuildInvocationTx(stellar.InvocationParams{
		SourceAccount: stellartest.SourceAccount,
		Contract:      addr,
		Function:      "decimals",
	})
	require.NoError(t, err)
	return b64
}

func TestSimulateEnvelopeRejectsFlagsItIgnores(t *testing.T) {
	b64 := testEnvelope(t)

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "source", args: []string{"--source", stellartest.SourceAccount}},
		{name: "headroom", args: []string{"--headroom", "50"}},
		{name: "decimals", args: []string{"--decimals", "6"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := runWithoutProber(t, append([]string{"simulate", "--envelope", b64}, tc.args...)...)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "--"+tc.name)
			assert.Contains(t, err.Error(), "envelope simulation")
		})
	}

	t.Run("all three together", func(t *testing.T) {
		err := runWithoutProber(t, "simulate", "--envelope", b64,
			"--source", stellartest.SourceAccount, "--headroom", "50", "--decimals", "6")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "envelope simulation")
	})

	t.Run("envelope alone is still accepted", func(t *testing.T) {
		_, err := runWithFake(t, stellartest.NewFake(t), "simulate", "--envelope", b64)
		require.NoError(t, err)
	})
}

func TestSimulateRejectsRepeatBelowOne(t *testing.T) {
	for _, n := range []string{"0", "-1", "-10"} {
		t.Run("repeat "+n, func(t *testing.T) {
			err := runWithoutProber(t, "simulate", stellartest.SACContract, "decimals", "--repeat", n)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "--repeat must be at least 1")
		})
	}

	t.Run("repeat 0 with --file", func(t *testing.T) {
		err := runWithoutProber(t, "simulate", "--file", "calls.json", "--repeat", "0")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "--repeat must be at least 1")
	})

	for _, n := range []string{"1", "2"} {
		t.Run("repeat "+n+" is valid", func(t *testing.T) {
			_, err := runWithFake(t, stellartest.NewFake(t), "simulate", stellartest.SACContract, "decimals", "--repeat", n)
			require.NoError(t, err)
		})
	}
}

func TestParseMaxIncreaseRejectsNonFinite(t *testing.T) {
	for _, in := range []string{"NaN", "nan", "Inf", "+Inf", "-Inf", "Infinity"} {
		t.Run(in, func(t *testing.T) {
			_, err := parseMaxIncrease(in, true)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "finite percentage")
		})
	}

	for _, in := range []string{"0", "0%", "10%"} {
		t.Run("valid "+in, func(t *testing.T) {
			_, err := parseMaxIncrease(in, true)
			require.NoError(t, err)
		})
	}
}

func TestParseMaxSpreadRejectsNonFinite(t *testing.T) {
	for _, in := range []string{"NaN", "Inf", "-Inf"} {
		t.Run(in, func(t *testing.T) {
			_, err := parseMaxSpread(in, 2)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "finite percentage")
		})
	}
}

func TestSimulateRejectsInvalidMaxIncrease(t *testing.T) {
	baseline := writeBaseline(t, map[string]any{
		"contract_id": stellartest.SACContract,
		"function":    "decimals",
		"cost":        recordedCost(),
	})

	for _, in := range []string{"NaN", "Inf", "-Inf", "-1%"} {
		t.Run(in, func(t *testing.T) {
			err := runWithoutProber(t, "simulate", stellartest.SACContract, "decimals",
				"--baseline", baseline, "--max-increase", in)
			require.Error(t, err)
		})
	}

	t.Run("zero is a valid boundary", func(t *testing.T) {
		_, err := runWithFake(t, stellartest.NewFake(t), "simulate", stellartest.SACContract, "decimals",
			"--baseline", baseline, "--max-increase", "0%")
		require.NoError(t, err)
	})
}

func TestHeadroomRejectsNegativeAndNonFinite(t *testing.T) {
	for _, in := range []string{"-1", "-0.5", "NaN", "Inf", "-Inf"} {
		t.Run("simulate "+in, func(t *testing.T) {
			err := runWithoutProber(t, "simulate", stellartest.SACContract, "decimals", "--headroom", in)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "--headroom")
		})

		t.Run("check "+in, func(t *testing.T) {
			err := runWithoutProber(t, "check", stellartest.SACContract, "--headroom", in)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "--headroom")
		})
	}

	for _, in := range []string{"0", "80"} {
		t.Run("valid "+in, func(t *testing.T) {
			_, err := runWithFake(t, stellartest.NewFake(t), "simulate", stellartest.SACContract, "decimals", "--headroom", in)
			require.NoError(t, err)
		})
	}
}

func TestSimulateRejectsNegativeDecimals(t *testing.T) {
	err := runWithoutProber(t, "simulate", stellartest.SACContract, "decimals", "--decimals", "-1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--decimals must be non-negative")

	err = runWithoutProber(t, "simulate", stellartest.SACContract, "decimals", "--decimals", "NaN")
	require.Error(t, err, "a non-integer decimals value must be rejected")

	_, err = runWithFake(t, stellartest.NewFake(t), "simulate", stellartest.SACContract, "decimals", "--decimals", "6")
	require.NoError(t, err)
}

func TestCheckRejectsInvalidConcurrency(t *testing.T) {
	for _, n := range []string{"0", "-1", "-8"} {
		t.Run(n, func(t *testing.T) {
			err := runWithoutProber(t, "check", stellartest.SACContract, "--concurrency", n)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "--concurrency must be at least 1")
		})
	}

	for _, n := range []string{"1", "2"} {
		t.Run("valid "+n, func(t *testing.T) {
			_, err := runWithFake(t, stellartest.NewFake(t), "check", stellartest.SACContract, "--concurrency", n)
			require.NoError(t, err)
		})
	}
}

func TestCheckRejectsNegativeTimeout(t *testing.T) {
	for _, d := range []string{"-1s", "-500ms"} {
		t.Run(d, func(t *testing.T) {
			err := runWithoutProber(t, "check", stellartest.SACContract, "--check-timeout", d)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "--check-timeout must not be negative")
		})
	}

	for _, d := range []string{"0", "5s"} {
		t.Run("valid "+d, func(t *testing.T) {
			_, err := runWithFake(t, stellartest.NewFake(t), "check", stellartest.SACContract, "--check-timeout", d)
			require.NoError(t, err)
		})
	}
}
