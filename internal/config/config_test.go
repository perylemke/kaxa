package config_test

import (
	"strings"
	"testing"

	"github.com/perylemke/kaxa/internal/config"
	"github.com/perylemke/kaxa/internal/provider/modal"
	"github.com/perylemke/kaxa/internal/provider/sprites"
	"github.com/perylemke/kaxa/internal/registry"
)

func testRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.Register(sprites.New()); err != nil {
		t.Fatalf("register sprites: %v", err)
	}
	if err := reg.Register(modal.New()); err != nil {
		t.Fatalf("register modal: %v", err)
	}
	return reg
}

func TestLoadFlagOverridesEnv(t *testing.T) {
	reg := testRegistry(t)
	t.Setenv("KAXA_DEFAULT_PROVIDER", "sprites")

	cfg, err := config.Load(config.LoadOptions{Provider: "modal"}, reg)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Provider != "modal" {
		t.Fatalf("provider = %q, want modal", cfg.Provider)
	}
}

func TestLoadFromEnv(t *testing.T) {
	reg := testRegistry(t)
	const token = "sprites-env-token" // #nosec G101 -- test fixture, not a real credential
	t.Setenv("KAXA_DEFAULT_PROVIDER", "sprites")
	t.Setenv("KAXA_SPRITES_TOKEN", token)
	t.Setenv("KAXA_MODAL_TOKEN_ID", "modal-id")
	t.Setenv("KAXA_MODAL_TOKEN_SECRET", "modal-secret")
	t.Setenv("KAXA_E2B_API_KEY", "e2b-key")
	t.Setenv("KAXA_E2B_TEMPLATE", "big")
	t.Setenv("KAXA_DOCKER_ID", "docker-user")
	t.Setenv("KAXA_DOCKER_PAT", "dckr_pat_fixture")
	t.Setenv("KAXA_DOCKER_TEMPLATE", "ubuntu:24.04")
	t.Setenv("KAXA_DAYTONA_API_KEY", "daytona-key")
	t.Setenv("KAXA_DAYTONA_TEMPLATE", "team-image")

	cfg, err := config.Load(config.LoadOptions{}, reg)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Provider != "sprites" {
		t.Fatalf("provider = %q, want sprites", cfg.Provider)
	}
	if cfg.Sprites.Token != token {
		t.Fatalf("sprites token = %q, want %q", cfg.Sprites.Token, token)
	}
	if cfg.Modal.TokenID != "modal-id" || cfg.Modal.TokenSecret != "modal-secret" {
		t.Fatalf("modal credentials not loaded from env")
	}
	if cfg.E2B.Template != "big" {
		t.Fatalf("e2b template = %q", cfg.E2B.Template)
	}
	if cfg.Docker.ID != "docker-user" || cfg.Docker.PAT != "dckr_pat_fixture" || cfg.Docker.Template != "ubuntu:24.04" {
		t.Fatalf("docker config = %+v", cfg.Docker)
	}
	if cfg.E2B.APIKey != "e2b-key" {
		t.Fatalf("e2b api key not loaded from env")
	}
	if cfg.Daytona.APIKey != "daytona-key" || cfg.Daytona.Template != "team-image" {
		t.Fatalf("daytona config = %+v", cfg.Daytona)
	}
}

func TestLoadBlaxelFromEnv(t *testing.T) {
	reg := testRegistry(t)
	t.Setenv("KAXA_DEFAULT_PROVIDER", "")
	t.Setenv("KAXA_BLAXEL_API_KEY", "bl-key")
	t.Setenv("KAXA_BLAXEL_WORKSPACE", "kaxa")
	t.Setenv("KAXA_BLAXEL_TEMPLATE", "blaxel/py-app:latest")
	t.Setenv("KAXA_BLAXEL_REGION", "eu-lon-1")
	t.Setenv("KAXA_BLAXEL_MEMORY", "8192")
	t.Setenv("KAXA_BLAXEL_DISK_PERCENT", "70")

	cfg, err := config.Load(config.LoadOptions{}, reg)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Blaxel.APIKey != "bl-key" || cfg.Blaxel.Workspace != "kaxa" || cfg.Blaxel.Template != "blaxel/py-app:latest" {
		t.Fatalf("blaxel config = %+v", cfg.Blaxel)
	}
	if cfg.Blaxel.Region != "eu-lon-1" || cfg.Blaxel.MemoryMB != 8192 || cfg.Blaxel.DiskPercent != 70 {
		t.Fatalf("blaxel placement = %+v", cfg.Blaxel)
	}
}

func TestLoadVercelFromEnv(t *testing.T) {
	reg := testRegistry(t)
	t.Setenv("KAXA_DEFAULT_PROVIDER", "")
	t.Setenv("KAXA_VERCEL_TOKEN", "vc-token")
	t.Setenv("KAXA_VERCEL_PROJECT", "my-project")
	t.Setenv("KAXA_VERCEL_TEAM", "team_abc")
	t.Setenv("KAXA_VERCEL_TEMPLATE", "team/image:1")

	cfg, err := config.Load(config.LoadOptions{}, reg)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	want := config.VercelConfig{Token: "vc-token", Project: "my-project", Team: "team_abc", Template: "team/image:1"}
	if cfg.Vercel != want {
		t.Fatalf("vercel config = %+v, want %+v", cfg.Vercel, want)
	}
}

func TestLoadUpstashFromEnv(t *testing.T) {
	const fixtureKey = "upstash-fixture-key" // #nosec G101 -- test fixture, not a real credential
	tests := []struct {
		name string
		env  string
		want config.UpstashConfig
	}{
		{
			name: "api key set",
			env:  fixtureKey,
			want: config.UpstashConfig{APIKey: fixtureKey},
		},
		{
			name: "api key unset",
			env:  "",
			want: config.UpstashConfig{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := testRegistry(t)
			t.Setenv("KAXA_DEFAULT_PROVIDER", "")
			t.Setenv("KAXA_UPSTASH_BOX_API_KEY", tt.env)

			cfg, err := config.Load(config.LoadOptions{}, reg)
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if cfg.Upstash != tt.want {
				t.Fatalf("upstash config = %+v, want %+v", cfg.Upstash, tt.want)
			}
		})
	}
}

func TestLoadRejectsBadBlaxelDiskPercent(t *testing.T) {
	reg := testRegistry(t)
	t.Setenv("KAXA_BLAXEL_DISK_PERCENT", "5")

	_, err := config.Load(config.LoadOptions{}, reg)
	if err == nil {
		t.Fatal("expected invalid disk percent error")
	}
}

func TestLoadRejectsBadBlaxelMemory(t *testing.T) {
	reg := testRegistry(t)
	t.Setenv("KAXA_BLAXEL_MEMORY", "big")

	_, err := config.Load(config.LoadOptions{}, reg)
	if err == nil {
		t.Fatal("expected invalid memory error")
	}
}

func TestValidateUnknownProvider(t *testing.T) {
	reg := testRegistry(t)
	const secret = "must-not-leak-token"
	t.Setenv("KAXA_SPRITES_TOKEN", secret)

	_, err := config.Load(config.LoadOptions{Provider: "unknown"}, reg)
	if err == nil {
		t.Fatal("expected unknown provider error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("error message must not contain token")
	}
}
