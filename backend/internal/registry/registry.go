package registry

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"research-platform/backend/internal/config"
)

type Client struct {
	cfg            config.Config
	authJSON       []byte
	auth           authn.Authenticator
	host           string
	localRef       string
	localTransport *http.Transport
}

type ImageInfo struct {
	ManifestDigest   string
	ConfigDigest     string
	LayerDigest      string
	CompressedSize   int64
	UncompressedSize int64
}

func New(cfg config.Config) *Client {
	c := &Client{cfg: cfg, host: strings.TrimSuffix(cfg.CustomImageRegistry, "/")}
	c.localRef = strings.TrimSuffix(cfg.CustomImageRepository, "/")
	if cfg.CustomImageRegistryAliasIP != "" && cfg.CustomImageRegistryAliasHost != "" {
		aliasHost, aliasIP := cfg.CustomImageRegistryAliasHost, cfg.CustomImageRegistryAliasIP
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err == nil && host == aliasHost {
				addr = net.JoinHostPort(aliasIP, port)
			}
			d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
			return d.DialContext(ctx, network, addr)
		}
		c.localTransport = tr
	}
	if cfg.CustomImageRegistryAuth != "" {
		if b, err := os.ReadFile(cfg.CustomImageRegistryAuth); err == nil {
			c.authJSON = b
			c.auth = authFromDockerConfig(b, c.host)
		}
	}
	return c
}

func authFromDockerConfig(data []byte, host string) authn.Authenticator {
	var cfg struct {
		Auths map[string]struct {
			Auth     string `json:"auth"`
			Username string `json:"username"`
			Password string `json:"password"`
		} `json:"auths"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return authn.Anonymous
	}
	for key, entry := range cfg.Auths {
		k := strings.TrimPrefix(strings.TrimPrefix(key, "https://"), "http://")
		if k != host {
			continue
		}
		user, pass := entry.Username, entry.Password
		if entry.Auth != "" {
			if raw, err := base64.StdEncoding.DecodeString(entry.Auth); err == nil {
				parts := strings.SplitN(string(raw), ":", 2)
				if len(parts) == 2 {
					user, pass = parts[0], parts[1]
				}
			}
		}
		if user != "" || pass != "" {
			return authn.FromConfig(authn.AuthConfig{Username: user, Password: pass})
		}
	}
	return authn.Anonymous
}

func (c *Client) AuthJSON() []byte { return c.authJSON }

func (c *Client) IsLocal(ref string) bool {
	return strings.HasPrefix(ref, c.host+"/")
}

func (c *Client) authFor(ref string) authn.Authenticator {
	if c.IsLocal(ref) {
		return c.auth
	}
	return authn.Anonymous
}

func (c *Client) parseRef(ref string) (name.Reference, error) {
	opts := []name.Option{name.WeakValidation}
	if c.IsLocal(ref) && c.cfg.CustomImageRegistryInsecure {
		opts = append(opts, name.Insecure)
	}
	return name.ParseReference(ref, opts...)
}

func (c *Client) options(ctx context.Context, ref string) []remote.Option {
	opts := []remote.Option{remote.WithContext(ctx), remote.WithAuth(c.authFor(ref))}
	if c.IsLocal(ref) && c.localTransport != nil {
		opts = append(opts, remote.WithTransport(c.localTransport))
	}
	return opts
}

// ResolvePinned resolves an image reference to a platform-specific immutable digest reference.
func (c *Client) ResolvePinned(ctx context.Context, imageRef string) (string, string, error) {
	ref, err := c.parseRef(imageRef)
	if err != nil {
		return "", "", err
	}
	desc, err := remote.Get(ref, c.options(ctx, imageRef)...)
	if err != nil {
		return "", "", err
	}
	if desc.MediaType.IsIndex() {
		idx, err := desc.ImageIndex()
		if err != nil {
			return "", "", err
		}
		im, err := idx.IndexManifest()
		if err != nil {
			return "", "", err
		}
		wantArch := c.cfg.PlatformArch
		if wantArch == "" {
			wantArch = "amd64"
		}
		for _, m := range im.Manifests {
			if m.Platform != nil && m.Platform.OS == "linux" && m.Platform.Architecture == wantArch {
				d := m.Digest.String()
				return ref.Context().Name() + "@" + d, d, nil
			}
		}
		return "", "", fmt.Errorf("镜像不包含 linux/%s 平台", wantArch)
	}
	if desc.MediaType == types.OCIManifestSchema1 || desc.MediaType == types.DockerManifestSchema2 || !desc.MediaType.IsIndex() {
		d := desc.Digest.String()
		return ref.Context().Name() + "@" + d, d, nil
	}
	return "", "", fmt.Errorf("不支持的镜像媒体类型 %s", desc.MediaType)
}

func (c *Client) Digest(ctx context.Context, imageRef string) (string, error) {
	ref, err := c.parseRef(imageRef)
	if err != nil {
		return "", err
	}
	desc, err := remote.Head(ref, c.options(ctx, imageRef)...)
	if err != nil {
		return "", err
	}
	return desc.Digest.String(), nil
}

func (c *Client) Inspect(ctx context.Context, imageRef string) (*ImageInfo, error) {
	ref, err := c.parseRef(imageRef)
	if err != nil {
		return nil, err
	}
	desc, err := remote.Get(ref, c.options(ctx, imageRef)...)
	if err != nil {
		return nil, err
	}
	if desc.MediaType.IsIndex() {
		return nil, fmt.Errorf("目标镜像仍是 manifest index，无法读取单镜像信息")
	}
	img, err := desc.Image()
	if err != nil {
		return nil, err
	}
	layers, err := img.Layers()
	if err != nil {
		return nil, err
	}
	if len(layers) == 0 {
		return nil, fmt.Errorf("镜像不包含任何层")
	}
	var total int64
	for _, l := range layers {
		sz, err := l.Size()
		if err != nil {
			return nil, err
		}
		total += sz
	}
	last := layers[len(layers)-1]
	lastDigest, err := last.Digest()
	if err != nil {
		return nil, err
	}
	rc, err := last.Uncompressed()
	if err != nil {
		return nil, err
	}
	uncompressed, err := io.Copy(io.Discard, rc)
	_ = rc.Close()
	if err != nil {
		return nil, err
	}
	cfgName, err := img.ConfigName()
	if err != nil {
		return nil, err
	}
	info := &ImageInfo{
		ManifestDigest:   desc.Digest.String(),
		ConfigDigest:     cfgName.String(),
		LayerDigest:      lastDigest.String(),
		CompressedSize:   total,
		UncompressedSize: uncompressed,
	}
	return info, nil
}

func (c *Client) Delete(ctx context.Context, imageRef string) error {
	ref, err := c.parseRef(imageRef)
	if err != nil {
		return err
	}
	return remote.Delete(ref, c.options(ctx, imageRef)...)
}

func (c *Client) TargetForTag(tag string) string {
	return c.localRef + ":" + tag
}

func (c *Client) TargetDigestRef(repository, digest string) string {
	return repository + "@" + digest
}

func PlatformOf(img v1.Image) string {
	cfg, err := img.ConfigFile()
	if err != nil || cfg == nil {
		return ""
	}
	return cfg.OS + "/" + cfg.Architecture
}
