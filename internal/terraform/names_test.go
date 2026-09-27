package terraform_test

import (
	"testing"

	"github.com/myerscode/tiv/internal/terraform"
)

func TestShortAddress(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		address string
		module  string
		want    string
	}{
		{
			name:    "root module leaves the address alone",
			address: "aws_s3_bucket.assets",
			module:  "",
			want:    "aws_s3_bucket.assets",
		},
		{
			name:    "one module prefix is trimmed",
			address: "module.ordering.aws_s3_bucket.assets",
			module:  "module.ordering",
			want:    "aws_s3_bucket.assets",
		},
		{
			name:    "nested module prefix is trimmed whole",
			address: "module.shop.module.ordering.aws_s3_bucket.assets",
			module:  "module.shop.module.ordering",
			want:    "aws_s3_bucket.assets",
		},
		{
			name:    "data source keeps its data prefix",
			address: "module.ordering.data.aws_region.current",
			module:  "module.ordering",
			want:    "data.aws_region.current",
		},
		{
			name:    "indexed module instance is trimmed",
			address: `module.site["eu"].aws_s3_bucket.assets`,
			module:  `module.site["eu"]`,
			want:    "aws_s3_bucket.assets",
		},
		{
			name:    "address outside the module is untouched",
			address: "module.analytics.aws_s3_bucket.assets",
			module:  "module.ordering",
			want:    "module.analytics.aws_s3_bucket.assets",
		},
		{
			name:    "module name that is a prefix of another is not trimmed",
			address: "module.ordering_v2.aws_s3_bucket.assets",
			module:  "module.ordering",
			want:    "module.ordering_v2.aws_s3_bucket.assets",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := terraform.ShortAddress(tt.address, tt.module); got != tt.want {
				t.Errorf("ShortAddress(%q, %q) = %q, want %q", tt.address, tt.module, got, tt.want)
			}
		})
	}
}

func TestParentModule(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		module string
		want   string
	}{
		{name: "root has no parent", module: "", want: ""},
		{name: "module called from root has no parent", module: "module.platform", want: ""},
		{name: "nested module gives the enclosing one", module: "module.platform.module.network", want: "module.platform"},
		{name: "deeper nesting gives the immediate parent", module: "module.a.module.b.module.c", want: "module.a.module.b"},
		{name: "indexed module instance keeps its key", module: `module.site["eu"].module.dns`, want: `module.site["eu"]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := terraform.ParentModule(tt.module); got != tt.want {
				t.Errorf("ParentModule(%q) = %q, want %q", tt.module, got, tt.want)
			}
		})
	}
}

func TestConfigAddress(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		address string
		want    string
	}{
		{name: "plain address is unchanged", address: "aws_s3_bucket.assets", want: "aws_s3_bucket.assets"},
		{name: "count index is stripped", address: "aws_subnet.private[2]", want: "aws_subnet.private"},
		{name: "for_each key is stripped", address: `aws_ssm_parameter.store_hours["downtown"]`, want: "aws_ssm_parameter.store_hours"},
		{name: "module instance key is stripped", address: `module.stores["downtown"].aws_s3_bucket.b`, want: "module.stores.aws_s3_bucket.b"},
		{name: "keys at every level are stripped", address: `module.site["eu"].module.dns[0].aws_route53_record.r["www"]`, want: "module.site.module.dns.aws_route53_record.r"},
		{name: "key containing a dot or bracket is one key", address: `aws_route53_record.r["www.example.com]"]`, want: "aws_route53_record.r"},
		{name: "escaped quote inside a key", address: `aws_s3_object.o["say \"hi\""]`, want: "aws_s3_object.o"},
		{name: "data source keeps its prefix", address: `data.aws_ami.web["x"]`, want: "data.aws_ami.web"},
		{name: "empty stays empty", address: "", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := terraform.ConfigAddress(tt.address); got != tt.want {
				t.Errorf("ConfigAddress(%q) = %q, want %q", tt.address, got, tt.want)
			}
		})
	}
}

func TestShortProvider(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		provider string
		want     string
	}{
		{
			name:     "registry source address becomes the type",
			provider: "registry.terraform.io/hashicorp/aws",
			want:     "aws",
		},
		{
			name:     "third-party namespace",
			provider: "registry.terraform.io/cloudflare/cloudflare",
			want:     "cloudflare",
		},
		{
			name:     "private registry host",
			provider: "tf.example.com/platform/vault",
			want:     "vault",
		},
		{
			name:     "bare type is unchanged",
			provider: "aws",
			want:     "aws",
		},
		{
			name:     "empty stays empty",
			provider: "",
			want:     "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := terraform.ShortProvider(tt.provider); got != tt.want {
				t.Errorf("ShortProvider(%q) = %q, want %q", tt.provider, got, tt.want)
			}
		})
	}
}
