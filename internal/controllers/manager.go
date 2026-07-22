package controllers

import (
	"context"
	"sync"

	"github.com/nats-io/nats.go"
	"go.uber.org/zap"

	"github.com/saraganabavank/sentinel/internal/cache"
	"github.com/saraganabavank/sentinel/internal/mcp"
	"github.com/saraganabavank/sentinel/internal/storage"
)

// Manager runs every Sentinel controller together in one process, mirroring
// how kube-controller-manager hosts many independent reconcile loops.
type Manager struct {
	Provider   *ProviderController
	Datasource *DatasourceController
	Policy     *PolicyController
	PIIPolicy  *PIIPolicyController
	Secret     *SecretController
	GitBackup  *GitBackupController
	Audit      *AuditController
}

type ManagerOptions struct {
	Store           *storage.TypedStore
	ProviderCache   *cache.ProviderCache
	DatasourceCache *cache.DatasourceCache
	MCPRegistry     mcp.MCPRegistry
	PolicyEngine    PolicyReloader
	Authorizer      RoleSetter
	PIIEngine       PIIReloader
	// GitBackupWorkDirRoot is where each GitBackup's persistent local
	// working tree lives (<root>/<gitbackup-name>). GitBackupController
	// always runs, the same as every other Kind's controller -- it's simply
	// idle if no GitBackup resources exist.
	GitBackupWorkDirRoot string
	// NATSConn and AuditSubject are optional: when NATSConn is nil the
	// AuditController is not started, since there is no fan-out to consume.
	NATSConn     *nats.Conn
	AuditSubject string
	Logger       *zap.Logger
}

func NewManager(opts ManagerOptions) *Manager {
	provider := NewProviderController(opts.Store, opts.ProviderCache, opts.Logger)
	datasource := NewDatasourceController(opts.Store, opts.DatasourceCache, opts.MCPRegistry, opts.Logger)
	policyController := NewPolicyController(opts.Store, opts.PolicyEngine, opts.Authorizer, opts.Logger)
	piiPolicyController := NewPIIPolicyController(opts.Store, opts.PIIEngine, opts.Logger)
	secret := NewSecretController(opts.Store, provider, datasource, opts.Logger)
	gitBackup := NewGitBackupController(opts.Store, opts.GitBackupWorkDirRoot, opts.Logger)
	var auditController *AuditController
	if opts.NATSConn != nil {
		auditController = NewAuditController(opts.Store, opts.NATSConn, opts.AuditSubject, opts.Logger)
	}
	return &Manager{
		Provider:   provider,
		Datasource: datasource,
		Policy:     policyController,
		PIIPolicy:  piiPolicyController,
		Secret:     secret,
		GitBackup:  gitBackup,
		Audit:      auditController,
	}
}

// Run starts every controller and blocks until ctx is cancelled and all of
// them have drained, returning the first fatal startup error, if any.
func (m *Manager) Run(ctx context.Context) error {
	all := []Controller{m.Provider, m.Datasource, m.Policy, m.PIIPolicy, m.Secret, m.GitBackup}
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
