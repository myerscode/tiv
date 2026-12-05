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
	if parent, _, found := strings.CutLast(moduleAddress, ".module."); found {
		return parent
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
	if _, name, found := strings.CutLast(provider, "/"); found {
		return name
	}
	return provider
}

// SplitAddress splits an address or expression reference on its dots, leaving
// alone any dot inside an instance key: `module.dns["example.com"].aws_zone.z`
// gives module, `dns["example.com"]`, aws_zone, z.
func SplitAddress(address string) []string {
	var parts []string
	start := 0
	inKey, inQuote := false, false
	for i := 0; i < len(address); i++ {
		switch c := address[i]; {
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
		case c == '.':
			parts = append(parts, address[start:i])
			start = i + 1
		}
	}
	return append(parts, address[start:])
}

// ModuleOf is the module address a resource address sits in, "" for the root
// module: `module.a.module.b["x.y"].aws_s3_bucket.b` gives
// `module.a.module.b["x.y"]`.
func ModuleOf(address string) string {
	parts := SplitAddress(address)
	i := 0
	for i+1 < len(parts) && parts[i] == "module" {
		i += 2
	}
	if i == 0 {
		return ""
	}
	return strings.Join(parts[:i], ".")
}

// BaseName is a name without its instance key: `x[0]` and `d["a.b"]` give x
// and d.
func BaseName(segment string) string {
	name, _, _ := strings.Cut(segment, "[")
	return name
}
