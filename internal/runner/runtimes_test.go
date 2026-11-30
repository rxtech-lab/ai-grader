package runner

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fakeTool(t *testing.T, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func TestRuntimesRouteByEndpoint(t *testing.T) {
	var r runtimes
	if _, ok := r.engine(appleEndpoint).(appleContainer); !ok {
		t.Fatal("Apple endpoint must use the container CLI")
	}
	if _, ok := r.engine("unix:///var/run/docker.sock").(docker); !ok {
		t.Fatal("Unix endpoints must use Docker")
	}
	if runtimeOf(appleEndpoint) != RuntimeContainer || runtimeOf("unix:///x") != RuntimeDocker {
		t.Fatal("runtime names do not follow endpoints")
	}
}

func TestSettingsAcceptBothRuntimes(t *testing.T) {
	ok := Settings{Runtime: RuntimeDocker, Image: "img:1", Capacity: 1}
	if err := ok.validate(); err != nil {
		t.Fatal(err)
	}
	apple := Settings{Runtime: RuntimeContainer, Image: "img:1", Capacity: 1}
	if err := apple.validate(); (err == nil) != appleSupported() {
		t.Fatalf("Apple container validation on %s/%s: %v", runtime.GOOS, runtime.GOARCH, err)
	}
	if err := (Settings{Runtime: "podman", Image: "img:1", Capacity: 1}).validate(); err == nil {
		t.Fatal("accepted an unknown runtime")
	}
}

const appleOwner = "0123456789abcdef0123456789abcdef"
const appleRID = "fedcba9876543210fedcba9876543210"

func TestAppleContainerListImagesAndResolve(t *testing.T) {
	if !appleSupported() {
		t.Skip("Apple container requires macOS on Apple silicon")
	}
	digest := "sha256:" + strings.Repeat("b", 64)
	name := "grader-" + appleOwner[:12] + "-" + appleRID
	fakeTool(t, "container", `
case "$1 $2" in
  "list --all")
    cat <<JSON
[{"id":"`+name+`","configuration":{"id":"`+name+`","labels":{"`+ownerLabel+`":"`+appleOwner+`","`+resourceLabel+`":"`+appleRID+`"}},"status":{"state":"running"}},
 {"id":"other","configuration":{"id":"other","labels":{}},"status":{"state":"stopped"}}]
JSON
    ;;
  "image inspect")
    echo '[{"id":"`+strings.Repeat("b", 64)+`","configuration":{"name":"docker.io/library/runner:1","creationDate":0,"descriptor":{"digest":"`+digest+`"}},"variants":[]}]'
    ;;
  "image list")
    echo '[{"id":"abc","configuration":{"name":"docker.io/library/runner:1","creationDate":"2026-01-02T03:04:05Z","descriptor":{"digest":"`+digest+`"}},"variants":[{"platform":{"os":"linux","architecture":"amd64"},"size":10},{"platform":{"os":"linux","architecture":"arm64"},"size":2500000}]}]'
    ;;
  *) echo "unexpected $*" >&2; exit 2 ;;
esac
`)
	ctx := context.Background()
	owned, err := appleContainer{}.list(ctx, appleEndpoint, appleOwner)
	if err != nil || len(owned) != 1 || owned[0].id != name || owned[0].resource != appleRID || !owned[0].running {
		t.Fatalf("list: %+v %v", owned, err)
	}
	info, err := (runtimes{}).resolve(ctx, RuntimeContainer, "runner:1")
	if err != nil || info.endpoint != appleEndpoint || info.id != "docker.io/library/runner:1" || info.digest != digest {
		t.Fatalf("resolve: %+v %v", info, err)
	}
	images, err := Images(ctx, RuntimeContainer)
	if err != nil || len(images) != 1 || images[0].Size != "2.5MB" || images[0].Digest != digest || images[0].Created == "" {
		t.Fatalf("images: %+v %v", images, err)
	}
}

func TestDockerImageList(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a Unix Docker CLI fixture")
	}
	t.Setenv("DOCKER_HOST", "unix:///fixture")
	t.Setenv("DOCKER_CONTEXT", "")
	fakeTool(t, "docker", `
[ "$1" = --host ] && [ "$3" = image ] && [ "$4" = ls ] || exit 2
echo '{"Repository":"ai-grader-runner","Tag":"local","Digest":"<none>","ID":"sha256:1","Size":"1.2GB","CreatedAt":"2026-01-01"}'
echo '{"Repository":"<none>","Tag":"<none>","Digest":"<none>","ID":"sha256:2","Size":"5MB","CreatedAt":"2026-01-01"}'
`)
	images, err := Images(context.Background(), RuntimeDocker)
	if err != nil || len(images) != 2 || images[0].Reference != "ai-grader-runner:local" || images[1].Reference != "sha256:2" || images[0].Digest != "" {
		t.Fatalf("images: %+v %v", images, err)
	}
}

func TestAppleInstallerAssetSelection(t *testing.T) {
	asset := func(name, url string, size int64) appleRelease {
		r := appleRelease{Tag: "1.7.1"}
		r.Assets = append(r.Assets, struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		}{name, url, size})
		return r
	}
	good := "container-1.7.1-installer-signed.pkg"
	name, url, err := asset(good, appleDownloadPrefix+"1.7.1/"+good, 169630704).installerAsset()
	if err != nil || name != good || url != appleDownloadPrefix+"1.7.1/"+good {
		t.Fatalf("signed installer: %q %q %v", name, url, err)
	}
	for _, bad := range []appleRelease{
		asset("container-installer-unsigned.pkg", appleDownloadPrefix+"1.7.1/container-installer-unsigned.pkg", 10),
		asset(good, "https://example.com/1.7.1/"+good, 10),
		asset(good, appleDownloadPrefix+"1.7.1/other.pkg", 10),
		asset(good, appleDownloadPrefix+"1.7.1/"+good, appleInstallerLimit+1),
	} {
		if _, _, err := bad.installerAsset(); err == nil {
			t.Fatalf("accepted %+v", bad.Assets)
		}
	}
	if !signedByAppleTeam("origin=Developer ID Installer: Apple Inc. - Containerization (UPBK2H6LZM)") ||
		signedByAppleTeam("origin=Developer ID Installer: Someone Else (UPBK2H6LZM)") ||
		signedByAppleTeam("origin=Developer ID Installer: Apple Inc. (AAAAAAAAAA)") {
		t.Fatal("team signature check is wrong")
	}
}
