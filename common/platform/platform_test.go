package platform_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/xtls/xray-core/common"
	. "github.com/xtls/xray-core/common/platform"
)

func TestNormalizeEnvName(t *testing.T) {
	cases := []struct {
		input  string
		output string
	}{
		{
			input:  "a",
			output: "A",
		},
		{
			input:  "a.a",
			output: "A_A",
		},
		{
			input:  "A.A.B",
			output: "A_A_B",
		},
	}
	for _, test := range cases {
		if v := NormalizeEnvName(test.input); v != test.output {
			t.Error("unexpected output: ", v, " want ", test.output)
		}
	}
}

func TestEnvFlag(t *testing.T) {
	v := EnvFlag{
		Name: "xxxxx.y",
	}.GetValueAsInt(10)
	if v != 10 {
		t.Error("env value: ", v)
	}
}

func TestGetAssetLocation(t *testing.T) {
	for _, key := range []string{AssetLocation, NormalizeEnvName(AssetLocation)} {
		// LookupEnv treats an empty value as an override. Register restoration
		// with Setenv, then really unset both names for the default-path case.
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	exec, err := os.Executable()
	common.Must(err)
	asset, err := os.CreateTemp(t.TempDir(), "asset-location-*")
	if err != nil {
		t.Fatal(err)
	}
	if err := asset.Close(); err != nil {
		t.Fatal(err)
	}
	name := filepath.Base(asset.Name())
	t.Run("default", func(t *testing.T) {
		if got, want := GetAssetLocation(name), filepath.Join(filepath.Dir(exec), name); got != want {
			t.Errorf("default asset location = %q, want %q", got, want)
		}
	})
	for _, key := range []string{AssetLocation, NormalizeEnvName(AssetLocation)} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, "/xray")
			want := "/xray/" + name
			if runtime.GOOS == "windows" {
				want = "\\xray\\" + name
			}
			if got := GetAssetLocation(name); got != want {
				t.Errorf("explicit asset location = %q, want %q", got, want)
			}
		})
	}
}

func TestGetAssetLocationRestoresEnvironment(t *testing.T) {
	before := map[string]string{
		AssetLocation:                   filepath.Join(t.TempDir(), "original"),
		NormalizeEnvName(AssetLocation): filepath.Join(t.TempDir(), "normalized"),
	}
	for key, value := range before {
		t.Setenv(key, value)
	}
	t.Run("isolated", TestGetAssetLocation)
	for key, want := range before {
		if got, present := os.LookupEnv(key); !present || got != want {
			t.Errorf("asset environment leaked: %s=%q (present=%t), want %q", key, got, present, want)
		}
	}
}

func TestResolveLuaFile(t *testing.T) {
	workingDir := t.TempDir()
	t.Chdir(workingDir)
	executable, err := os.Executable()
	common.Must(err)
	file, err := os.CreateTemp(filepath.Dir(executable), "lua-*.lua")
	common.Must(err)
	common.Must(file.Close())
	defer os.Remove(file.Name())

	name := filepath.Base(file.Name())
	paths := []string{
		filepath.Join(t.TempDir(), name),
		filepath.Join(t.TempDir(), name),
		filepath.Join(workingDir, name),
		file.Name(),
	}
	t.Setenv(ConfdirLocation, filepath.Dir(paths[0]))
	t.Setenv(ConfigLocation, filepath.Dir(paths[1]))
	for _, path := range paths[:3] {
		common.Must(os.WriteFile(path, nil, 0o600))
	}
	if got, err := ResolveLuaFile(paths[2]); err != nil || got != paths[2] {
		t.Fatalf("absolute path = %q, %v; want %q", got, err, paths[2])
	}
	for i, want := range paths {
		if i == 2 {
			t.Setenv(ConfdirLocation, "")
			t.Setenv(ConfigLocation, "")
		}
		if got, err := ResolveLuaFile(name); err != nil || got != want {
			t.Fatalf("resolved path = %q, %v; want %q", got, err, want)
		}
		common.Must(os.Remove(want))
	}
	if _, err := ResolveLuaFile(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file error = %v", err)
	}

	t.Setenv(ConfdirLocation, filepath.Dir(paths[0]))
	t.Setenv(ConfigLocation, filepath.Dir(paths[1]))
	common.Must(os.Mkdir(paths[0], 0o700))
	common.Must(os.WriteFile(paths[1], nil, 0o600))
	for _, path := range []string{"", name, filepath.Join(t.TempDir(), name)} {
		if _, err := ResolveLuaFile(path); err == nil {
			t.Fatalf("accepted invalid path %q", path)
		}
	}
}
