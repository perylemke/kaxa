package cli

import (
	"strings"
	"testing"
)

const fractionalCPU = "1.5"

func TestResolveWizardComputeByProvider(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		provider string
		in       createFormResult
		wantCPU  float64
		wantMem  int
		wantDisk int
		wantErr  string
	}{
		{name: "generic parses inputs", provider: spritesProviderName, in: createFormResult{cpuInput: "2", memoryInput: "512"}, wantCPU: 2, wantMem: 512},
		{name: "generic rejects bad cpu", provider: spritesProviderName, in: createFormResult{cpuInput: "abc"}, wantErr: "cpu"},
		{name: "docker default", provider: formProviderDocker, in: createFormResult{dockerSizePreset: formPresetDefault}},
		{name: "docker empty preset", provider: formProviderDocker, in: createFormResult{}},
		{name: "docker preset small", provider: formProviderDocker, in: createFormResult{dockerSizePreset: "small"}, wantCPU: 2, wantMem: 4096},
		{name: "docker unknown preset", provider: formProviderDocker, in: createFormResult{dockerSizePreset: "huge"}, wantErr: `invalid Docker size preset "huge"`},
		{name: "docker custom ok", provider: formProviderDocker, in: createFormResult{dockerSizePreset: formPresetDockerCustom, cpuInput: "3", memoryInput: "6000"}, wantCPU: 3, wantMem: 6000},
		{name: "docker custom missing memory", provider: formProviderDocker, in: createFormResult{dockerSizePreset: formPresetDockerCustom, cpuInput: "3"}, wantErr: "needs both CPU and memory"},
		{name: "docker custom fractional cpu", provider: formProviderDocker, in: createFormResult{dockerSizePreset: formPresetDockerCustom, cpuInput: fractionalCPU, memoryInput: "2048"}, wantErr: "whole number of cores"},
		{name: "docker custom bad input", provider: formProviderDocker, in: createFormResult{dockerSizePreset: formPresetDockerCustom, cpuInput: "x", memoryInput: "2048"}, wantErr: "cpu"},
		{name: "modal presets", provider: formProviderModal, in: createFormResult{cpuPreset: "2", memoryPreset: "2048"}, wantCPU: 2, wantMem: 2048},
		{name: "modal bad cpu", provider: formProviderModal, in: createFormResult{cpuPreset: "99"}, wantErr: `invalid CPU preset "99"`},
		{name: "modal bad memory", provider: formProviderModal, in: createFormResult{memoryPreset: "7"}, wantErr: `invalid memory preset "7"`},
		{name: "blaxel disk and memory", provider: formProviderBlaxel, in: createFormResult{diskInput: " 40 ", memoryPreset: "4096"}, wantMem: 4096, wantDisk: 40},
		{name: "blaxel default memory", provider: formProviderBlaxel, in: createFormResult{memoryPreset: formPresetDefault}},
		{name: "blaxel bad memory", provider: formProviderBlaxel, in: createFormResult{memoryPreset: "lots"}, wantErr: "memory must be a whole number"},
		{name: "blaxel zero memory", provider: formProviderBlaxel, in: createFormResult{memoryPreset: "0"}, wantErr: "memory must be a whole number"},
		{name: "blaxel disk out of range", provider: formProviderBlaxel, in: createFormResult{diskInput: "5"}, wantErr: "disk percent"},
		{name: "blaxel empty disk resets", provider: formProviderBlaxel, in: createFormResult{DiskPercent: 50}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := tt.in
			err := resolveWizardCompute(tt.provider, &r)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if r.CPU != tt.wantCPU || r.MemoryMiB != tt.wantMem || r.DiskPercent != tt.wantDisk {
				t.Fatalf("got cpu=%v mem=%d disk=%d, want cpu=%v mem=%d disk=%d",
					r.CPU, r.MemoryMiB, r.DiskPercent, tt.wantCPU, tt.wantMem, tt.wantDisk)
			}
		})
	}
}

func TestModalCPUFromPreset(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		preset  string
		input   string
		want    float64
		wantErr string
	}{
		{name: "empty", want: 0},
		{name: "default", preset: formPresetDefault, want: 0},
		{name: "listed preset", preset: "0.5", want: 0.5},
		{name: "other valid", preset: formPresetCPUOther, input: " 1.25 ", want: 1.25},
		{name: "other empty", preset: formPresetCPUOther, input: "  ", wantErr: "cpu is required"},
		{name: "other not a number", preset: formPresetCPUOther, input: "x", wantErr: "greater than zero"},
		{name: "other zero", preset: formPresetCPUOther, input: "0", wantErr: "greater than zero"},
		{name: "unknown preset", preset: "3", wantErr: `invalid CPU preset "3"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := modalCPUFromPreset(tt.preset, tt.input)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

func TestModalMemoryFromPreset(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		preset  string
		input   string
		want    int
		wantErr string
	}{
		{name: "empty", want: 0},
		{name: "default", preset: formPresetDefault, want: 0},
		{name: "listed preset", preset: "2048", want: 2048},
		{name: "other valid", preset: formPresetMemOther, input: " 3000 ", want: 3000},
		{name: "other empty", preset: formPresetMemOther, wantErr: "memory is required"},
		{name: "other not a number", preset: formPresetMemOther, input: "x", wantErr: "whole number of MiB"},
		{name: "other zero", preset: formPresetMemOther, input: "0", wantErr: "whole number of MiB"},
		{name: "non numeric preset", preset: "big", wantErr: `invalid memory preset "big"`},
		{name: "numeric preset outside list", preset: "3", wantErr: `invalid memory preset "3"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := modalMemoryFromPreset(tt.preset, tt.input)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}

func TestApplyFlagsToComputePresets(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		provider string
		flags    createFlags
		want     createFormResult
	}{
		{name: "no compute flags leaves result", provider: formProviderModal, want: createFormResult{}},
		{name: "modal listed values", provider: formProviderModal, flags: createFlags{CPU: 2, MemoryMiB: 4096}, want: createFormResult{cpuPreset: "2", memoryPreset: "4096"}},
		{name: "modal other values", provider: formProviderModal, flags: createFlags{CPU: 3, MemoryMiB: 3000}, want: createFormResult{cpuPreset: formPresetCPUOther, cpuInput: "3", memoryPreset: formPresetMemOther, memoryInput: "3000"}},
		{name: "modal only memory", provider: formProviderModal, flags: createFlags{MemoryMiB: 1024}, want: createFormResult{cpuPreset: formPresetDefault, memoryPreset: "1024"}},
		{name: "modal only cpu", provider: formProviderModal, flags: createFlags{CPU: 0.5}, want: createFormResult{cpuPreset: "0.5", memoryPreset: formPresetDefault}},
		{name: "docker matches size", provider: formProviderDocker, flags: createFlags{CPU: 4, MemoryMiB: 8192}, want: createFormResult{dockerSizePreset: "medium"}},
		{name: "docker defaults filled", provider: formProviderDocker, flags: createFlags{CPU: 2}, want: createFormResult{dockerSizePreset: "small"}},
		{name: "docker default cpu from memory", provider: formProviderDocker, flags: createFlags{MemoryMiB: 4096}, want: createFormResult{dockerSizePreset: "small"}},
		{name: "docker custom pair", provider: formProviderDocker, flags: createFlags{CPU: 3, MemoryMiB: 5000}, want: createFormResult{dockerSizePreset: formPresetDockerCustom, cpuInput: "3", memoryInput: "5000"}},
		{name: "blaxel listed memory and disk", provider: formProviderBlaxel, flags: createFlags{MemoryMiB: 2048, DiskPercent: 30}, want: createFormResult{memoryPreset: "2048", diskInput: "30"}},
		{name: "blaxel off-list memory", provider: formProviderBlaxel, flags: createFlags{MemoryMiB: 3000}, want: createFormResult{memoryPreset: "3000"}},
		{name: "generic inputs", provider: spritesProviderName, flags: createFlags{CPU: 1.5, MemoryMiB: 256}, want: createFormResult{cpuInput: fractionalCPU, memoryInput: "256"}},
		{name: "generic only cpu", provider: "e2b", flags: createFlags{CPU: 2}, want: createFormResult{cpuInput: "2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var r createFormResult
			applyFlagsToComputePresets(tt.provider, tt.flags, &r)
			if r.cpuPreset != tt.want.cpuPreset || r.cpuInput != tt.want.cpuInput ||
				r.memoryPreset != tt.want.memoryPreset || r.memoryInput != tt.want.memoryInput ||
				r.dockerSizePreset != tt.want.dockerSizePreset || r.diskInput != tt.want.diskInput {
				t.Fatalf("got %+v, want %+v", r, tt.want)
			}
		})
	}
}

func TestApplyBlaxelFlagsDiskWithoutMemory(t *testing.T) {
	t.Parallel()
	var r createFormResult
	applyBlaxelFlagsToComputePresets(createFlags{DiskPercent: 25}, &r)
	if r.diskInput != "25" || r.memoryPreset != "" {
		t.Fatalf("got disk=%q memory=%q", r.diskInput, r.memoryPreset)
	}
}

func TestSeedBlaxelMemoryPresetZero(t *testing.T) {
	t.Parallel()
	preset, input := seedBlaxelMemoryPreset(0)
	if preset != formPresetDefault || input != "" {
		t.Fatalf("got %q, %q", preset, input)
	}
}

func TestDockerSizeKeyFor(t *testing.T) {
	t.Parallel()
	if got := dockerSizeKeyFor(8, 16384); got != "large" {
		t.Fatalf("got %q, want large", got)
	}
	if got := dockerSizeKeyFor(8, 1); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}

func TestEnsureWizardPresetDefaults(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		provider string
		check    func(r createFormResult) bool
	}{
		{name: "modal", provider: formProviderModal, check: func(r createFormResult) bool {
			return r.cpuPreset == formPresetDefault && r.memoryPreset == formPresetDefault && r.dockerSizePreset == ""
		}},
		{name: "docker", provider: formProviderDocker, check: func(r createFormResult) bool {
			return r.dockerSizePreset == formPresetDefault && r.memoryPreset == ""
		}},
		{name: "blaxel", provider: formProviderBlaxel, check: func(r createFormResult) bool {
			return r.memoryPreset == formPresetDefault && r.cpuPreset == ""
		}},
		{name: "other provider untouched", provider: spritesProviderName, check: func(r createFormResult) bool {
			return r.cpuPreset == "" && r.memoryPreset == "" && r.dockerSizePreset == ""
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := createFormResult{Provider: tt.provider}
			ensureWizardPresetDefaults(&r)
			if !tt.check(r) {
				t.Fatalf("unexpected result %+v", r)
			}
		})
	}
}

func TestEnsureWizardPresetDefaultsKeepsChosenValues(t *testing.T) {
	t.Parallel()
	r := createFormResult{Provider: formProviderModal, cpuPreset: "2", memoryPreset: "1024"}
	ensureWizardPresetDefaults(&r)
	if r.cpuPreset != "2" || r.memoryPreset != "1024" {
		t.Fatalf("chosen presets overwritten: %+v", r)
	}
}

func TestValidateDiskPercentInput(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"", "  ", "10", "95", " 50 "} {
		if err := validateDiskPercentInput(in); err != nil {
			t.Errorf("%q: unexpected error %v", in, err)
		}
	}
	for _, in := range []string{"9", "96", "abc", "5.5"} {
		if err := validateDiskPercentInput(in); err == nil {
			t.Errorf("%q: expected error", in)
		}
	}
}
