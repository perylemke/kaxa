package upstash

import "testing"

func TestLayout(t *testing.T) {
	t.Parallel()
	p := New()
	if got := p.HomeDir(); got != defaultExecDir {
		t.Fatalf("HomeDir = %q", got)
	}
	tests := []struct {
		repo, want string
		wantErr    bool
	}{
		{"app", "/workspace/home/app", false},
		{"", "", true},
		{".", "", true},
		{"..", "", true},
		{"/", "", true},
		{"a/b", "", true},
		{`a\b`, "", true},
		{"a\x00b", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.repo, func(t *testing.T) {
			t.Parallel()
			got, err := p.RepoDir(tt.repo)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("RepoDir(%q) = %q, %v; want %q, err=%v", tt.repo, got, err, tt.want, tt.wantErr)
			}
		})
	}
}
