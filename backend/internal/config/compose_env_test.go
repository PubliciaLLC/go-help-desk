package config_test

import (
	"bufio"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

// TestComposeForwardedEnvVars verifies that every documented environment variable
// is forwarded in docker-compose.yml's app service, or is listed in Compose-only
// variables (GHD_VERSION, COMPOSE_PROFILES, HTTP_BIND, DB_PORT).
func TestComposeForwardedEnvVars(t *testing.T) {
	// Read .env.example
	envFile := "../../../docker/.env.example"
	envContent, err := os.ReadFile(envFile)
	require.NoError(t, err, "failed to read %s", envFile)

	// Parse variable names from .env.example
	// Variables can be commented or uncommented, but named anywhere as VAR_NAME=value or # VAR_NAME=value
	vars := parseEnvVars(string(envContent))

	// Read docker-compose.yml
	composeFile := "../../../docker/docker-compose.yml"
	composeContent, err := os.ReadFile(composeFile)
	require.NoError(t, err, "failed to read %s", composeFile)

	// Parse YAML to extract app service environment variables
	var compose map[string]interface{}
	err = yaml.Unmarshal(composeContent, &compose)
	require.NoError(t, err, "failed to parse docker-compose.yml")

	services, ok := compose["services"].(map[string]interface{})
	require.True(t, ok, "services section not found in docker-compose.yml")

	appService, ok := services["app"].(map[string]interface{})
	require.True(t, ok, "app service not found in docker-compose.yml")

	environment, ok := appService["environment"].(map[string]interface{})
	require.True(t, ok, "environment section not found in app service")

	// A variable counts as forwarded only if its value interpolates itself
	// from docker/.env. A key with a hard-coded value would pass a key-only
	// check while ignoring whatever the operator wrote in .env.
	composeVars := make(map[string]bool)
	for k, v := range environment {
		composeVars[k] = interpolates(k, v)
	}

	// Compose-only variables that don't need to be in .env.example
	composeOnly := map[string]bool{
		"GHD_VERSION":      true,
		"COMPOSE_PROFILES": true,
		"HTTP_BIND":        true, // Used in ports:, not by the server
		"DB_PORT":          true, // Used in ports:, not by the server
		"DATABASE_URL":     true, // Fixed in compose
		"HTTP_PORT":        true, // Fixed in compose
		"ATTACHMENT_DIR":   true, // Fixed in compose
	}

	// Check each documented variable
	for _, varName := range vars {
		if composeOnly[varName] {
			continue
		}
		require.True(t, composeVars[varName],
			"variable %s from .env.example is not forwarded in docker-compose.yml app.environment", varName)
	}
}

// interpolates reports whether a Compose environment value reads name from
// the operator's .env, as ${NAME}, ${NAME:-default} or ${NAME:?message}.
func interpolates(name string, value interface{}) bool {
	str, ok := value.(string)
	return ok && strings.Contains(str, "${"+name)
}

func TestInterpolates(t *testing.T) {
	require.True(t, interpolates("AUTH_THROTTLE_DELAY", "${AUTH_THROTTLE_DELAY:-1s}"))
	require.True(t, interpolates("SESSION_SECRET", "${SESSION_SECRET:?set it}"))
	require.True(t, interpolates("X", "${X}"))
	// The case that matters: a hard-coded value is not a forward.
	require.False(t, interpolates("AUTH_THROTTLE_DELAY", "1s"))
	// Interpolating some other variable is not a forward either.
	require.False(t, interpolates("AUTH_THROTTLE_DELAY", "${OTHER:-1s}"))
	require.False(t, interpolates("X", 10))
}

// parseEnvVars extracts all variable names from .env.example
func parseEnvVars(content string) []string {
	var vars []string
	scanner := bufio.NewScanner(strings.NewReader(content))
	// Match lines like: VAR_NAME=value or # VAR_NAME=value
	re := regexp.MustCompile(`^#?\s*([A-Z_][A-Z0-9_]*)\s*=`)

	seen := make(map[string]bool)
	for scanner.Scan() {
		line := scanner.Text()
		matches := re.FindStringSubmatch(line)
		if len(matches) > 1 {
			varName := matches[1]
			if !seen[varName] {
				vars = append(vars, varName)
				seen[varName] = true
			}
		}
	}
	return vars
}

// TestComposeEnvDefaults verifies that forwarded variables have sensible defaults
func TestComposeEnvDefaults(t *testing.T) {
	composeFile := "../../../docker/docker-compose.yml"
	composeContent, err := os.ReadFile(composeFile)
	require.NoError(t, err, "failed to read %s", composeFile)

	var compose map[string]interface{}
	err = yaml.Unmarshal(composeContent, &compose)
	require.NoError(t, err, "failed to parse docker-compose.yml")

	services := compose["services"].(map[string]interface{})
	appService := services["app"].(map[string]interface{})
	environment := appService["environment"].(map[string]interface{})

	// Check for expected variables with correct defaults
	cases := []struct {
		varName       string
		expectedValue string // substring to find in the value
	}{
		{"AUTH_RATE_LIMIT_PER_MINUTE", "10"},
		{"AUTH_THROTTLE_DELAY", "1s"},
		{"ACTOR_RATE_LIMIT_PER_MINUTE", "300"},
		{"OAUTH_RATE_LIMIT_PER_MINUTE", "600"},
		{"LOG_LEVEL", "info"},
	}

	for _, tc := range cases {
		value, ok := environment[tc.varName]
		require.True(t, ok, "variable %s not found in compose environment", tc.varName)
		require.Contains(t, value.(string), tc.expectedValue,
			"default value for %s does not contain expected %s; got %s",
			tc.varName, tc.expectedValue, value.(string))
	}
}

// TestComposePublishedPorts pins the two host ports: the defaults, and that the
// database is on loopback whatever DB_PORT says.
func TestComposePublishedPorts(t *testing.T) {
	b, err := os.ReadFile("../../../docker/docker-compose.yml")
	require.NoError(t, err)
	var compose struct {
		Services map[string]struct {
			Ports []string `yaml:"ports"`
		} `yaml:"services"`
	}
	require.NoError(t, yaml.Unmarshal(b, &compose))
	require.Equal(t, []string{"${HTTP_BIND:-8080}:8080"}, compose.Services["app"].Ports)
	require.Equal(t, []string{"127.0.0.1:${DB_PORT:-5432}:5432"}, compose.Services["db"].Ports)
}

// composeDefaultTag is the image tag Compose pulls when GHD_VERSION is unset.
//
// It is the beta tag, not the GA tag, on purpose: while 1.3.0 is a pre-release
// the release workflow publishes only ghcr.io/publiciallc/go-help-desk:1.3.0-beta
// (a pre-release tag never moves :latest and publishes no major.minor tag), so
// a default of 1.3.0 would make a clean `docker compose up -d` fail to pull.
//
// GA FLIP: when v1.3.0 is tagged, change this constant, the three
// ${GHD_VERSION:-...} defaults in docker/docker-compose.yml and
// docker/docker-compose.build.yml, and the GHD_VERSION example in
// docker/.env.example to the GA tag together. This test then fails until all
// of them agree, which is the point.
const composeDefaultTag = "1.3.0-beta"

// TestComposeDefaultImageTag pins the GHD_VERSION default on every line that
// restates it, and checks that .env.example's example agrees.
func TestComposeDefaultImageTag(t *testing.T) {
	const prefix = "ghcr.io/publiciallc/go-help-desk:${GHD_VERSION:-"
	want := prefix + composeDefaultTag + "}"

	cases := []struct {
		file  string
		lines int
	}{
		{"../../../docker/docker-compose.yml", 2},
		{"../../../docker/docker-compose.build.yml", 1},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			b, err := os.ReadFile(tc.file)
			require.NoError(t, err)
			found := 0
			for _, line := range strings.Split(string(b), "\n") {
				if !strings.Contains(line, prefix) {
					continue
				}
				found++
				require.Contains(t, line, want,
					"%s: the GHD_VERSION default is not %q. If v1.3.0 is being tagged this is the GA flip: "+
						"change composeDefaultTag and every default together.", tc.file, composeDefaultTag)
			}
			require.Equal(t, tc.lines, found, "%s: expected %d image lines using the GHD_VERSION default", tc.file, tc.lines)
		})
	}

	b, err := os.ReadFile("../../../docker/.env.example")
	require.NoError(t, err)
	require.Contains(t, string(b), "\n#GHD_VERSION="+composeDefaultTag+"\n",
		"docker/.env.example must show the same default as the Compose files")
}
