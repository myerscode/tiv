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

// ConfigAddress strips every instance key from an address, so
// `module.site["eu"].aws_subnet.private[0]` gives
// "module.site.aws_subnet.private": the one name the configuration knows a
// resource by, however many instances count or for_each give it.
func ConfigAddress(address string) string {
	var b strings.Builder
	inKey, inQuote := false, false
	for i := 0; i < len(address); i++ {
		c := address[i]
		switch {
		case inQuote:
			switch c {
			case '\\':
				i++ // keep an escaped quote from closing the string
			case '"':
				inQuote = false
			}
		case inKey:
			switch c {
			case '"':
				inQuote = true
			case ']':
				inKey = false
			}
		case c == '[':
			inKey = true
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// ShortProvider trims a provider source address to its type, so
// "registry.terraform.io/hashicorp/aws" gives "aws".
func ShortProvider(provider string) string {
	if i := strings.LastIndex(provider, "/"); i != -1 {
		return provider[i+1:]
	}
	return provider
}
