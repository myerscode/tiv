package terraform

import "strings"

// ShortAddress trims the module prefix from a resource address, so
// ("module.ordering.aws_s3_bucket.assets", "module.ordering") gives
// "aws_s3_bucket.assets".
func ShortAddress(address, moduleAddress string) string {
	if moduleAddress == "" {
		return address
	}
	return strings.TrimPrefix(address, moduleAddress+".")
}

// ParentModule is the address of the module enclosing a module address, so
// "module.platform.module.network" gives "module.platform". A module called
// from the root, and the root itself, give "".
func ParentModule(moduleAddress string) string {
	if i := strings.LastIndex(moduleAddress, ".module."); i != -1 {
		return moduleAddress[:i]
	}
	return ""
}

// ShortProvider trims a provider source address to its type, so
// "registry.terraform.io/hashicorp/aws" gives "aws".
func ShortProvider(provider string) string {
	if i := strings.LastIndex(provider, "/"); i != -1 {
		return provider[i+1:]
	}
	return provider
}
