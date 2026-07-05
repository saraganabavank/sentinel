package controllers

import (
	"context"
	"sync"

	"github.com/nats-io/nats.go"
	"go.uber.org/zap"

	"github.com/example/sentinel/internal/cache"
	"github.com/example/sentinel/internal/mcp"
	"github.com/example/sentinel/internal/storage"
)

// Manager runs every Sentinel controller together in one process, mirroring
// how kube-controller-manager hosts many independent reconcile loops.
type Manager struct {
	Provider   *ProviderController
	Datasource *DatasourceController
	Tool       *ToolController
	Policy     *PolicyController
	PIIPolicy  *PIIPolicyController
	Secret     *SecretController
	Audit      *AuditController
}

type ManagerOptions struct {
	Store           *storage.TypedStore
	ProviderCache   *cache.ProviderCache
	DatasourceCache *cache.DatasourceCache
	ToolCache       *cache.ToolCache
	MCPRegistry     mcp.MCPRegistry
	PolicyEngine    PolicyReloader
	Authorizer      RoleSetter
	PIIEngine       PIIReloader
	// NATSConn and AuditSubject are optional: when NATSConn is nil the
	// AuditController is not started, since there is no fan-out to consume.
	NATSConn     *nats.Conn
	AuditSubject string
	Logger       *zap.Logger
}

func NewManager(opts ManagerOptions) *Manager {
	provider := NewProviderController(opts.Store, opts.ProviderCache, opts.Logger)
	datasource := NewDatasourceController(opts.Store, opts.DatasourceCache, opts.MCPRegistry, opts.Logger)
	tool := NewToolController(opts.Store, opts.ToolCache, opts.Logger)
	policyController := NewPolicyController(opts.Store, opts.PolicyEngine, opts.Authorizer, opts.Logger)
	piiPolicyController := NewPIIPolicyController(opts.Store, opts.PIIEngine, opts.Logger)
	secret := NewSecretController(opts.Store, provider, datasource, opts.Logger)
	var auditController *AuditController
	if opts.NATSConn != nil {
		auditController = NewAuditController(opts.Store, opts.NATSConn, opts.AuditSubject, opts.Logger)
	}
	return &Manager{
		Provider:   provider,
		Datasource: datasource,
		Tool:       tool,
		Policy:     policyController,
		PIIPolicy:  piiPolicyController,
		Secret:     secret,
		Audit:      auditController,
	}
}

// Run starts every controller and blocks until ctx is cancelled and all of
// them have drained, returning the first fatal startup error, if any.
func (m *Manager) Run(ctx context.Context) error {
	all := []Controller{m.Provider, m.Datasource, m.Tool, m.Policy, m.PIIPolicy, m.Secret}
	if m.Audit != nil {
		all = append(all, m.Audit)
	}
	errCh := make(chan error, len(all))
	var wg sync.WaitGroup
	for _, controller := range all {
		wg.Add(1)
		go func(c Controller) {
			defer wg.Done()
			if err := c.Run(ctx); err != nil {
				select {
				case errCh <- err:
				default:
				}
			}
		}(controller)
	}
	wg.Wait()
	select {
	case err := <-errCh:
		return err
	default:
		return nil
	}
}
