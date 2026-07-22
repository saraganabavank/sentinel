// Package storage contains typed etcd key helpers and storage wrappers for Sentinel.
package storage

import "strings"

const PrefixSentinel = "/sentinel"

const (
	ServiceAccountsPrefix = PrefixSentinel + "/serviceaccounts"
	PoliciesPrefix        = PrefixSentinel + "/policies"
	PolicyBindingsPrefix  = PrefixSentinel + "/policybindings"
	ProvidersPrefix       = PrefixSentinel + "/providers"
	DatasourcesPrefix     = PrefixSentinel + "/datasources"
	SecretsPrefix         = PrefixSentinel + "/secrets"
	AuditPrefix           = PrefixSentinel + "/audit"
	PIIPoliciesPrefix     = PrefixSentinel + "/piipolicies"
	GitBackupsPrefix      = PrefixSentinel + "/gitbackups"
)

func join(prefix string, parts ...string) string {
	segments := make([]string, 0, len(parts)+1)
	segments = append(segments, strings.TrimRight(prefix, "/"))
	for _, part := range parts {
		part = strings.Trim(part, "/")
		if part == "" {
			continue
		}
		segments = append(segments, part)
	}
	return strings.Join(segments, "/")
}

func ServiceAccountKey(name string) string { return join(ServiceAccountsPrefix, name) }
func PolicyKey(name string) string         { return join(PoliciesPrefix, name) }
func PolicyBindingKey(name string) string  { return join(PolicyBindingsPrefix, name) }
func ProviderKey(name string) string       { return join(ProvidersPrefix, name) }
func DatasourceKey(name string) string     { return join(DatasourcesPrefix, name) }
func SecretKey(name string) string         { return join(SecretsPrefix, name) }
func PIIPolicyKey(name string) string      { return join(PIIPoliciesPrefix, name) }
func GitBackupKey(name string) string      { return join(GitBackupsPrefix, name) }
func AuditKey(tenant, date, timestamp, id string) string {
	return join(AuditPrefix, tenant, date, timestamp, id)
}
func AuditTenantPrefix(tenant string) string { return join(AuditPrefix, tenant) }
