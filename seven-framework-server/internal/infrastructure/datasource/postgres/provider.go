package postgres

import (
	"database/sql"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/infrastructure/datasource/store"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/config"
	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"
)

type Provider struct {
	*store.StatementTimer
	cfg        config.PostgresConfig
	db         *sql.DB
	sqlxDB     *sqlx.DB
	transactor store.Transactor
}

func NewProvider(cfg config.PostgresConfig, log *zap.Logger) (*Provider, error) {
	timer := &store.StatementTimer{}
	db, err := openDB(cfg, log, timer)
	if err != nil {
		return nil, err
	}
	sqlxDB := store.NewSQLXDB(db, driverName)
	return &Provider{
		StatementTimer: timer,
		cfg:            cfg,
		db:             db,
		sqlxDB:         sqlxDB,
		transactor:     store.NewSQLXTransactor(sqlxDB),
	}, nil
}

func (p *Provider) Driver() string {
	return "postgres"
}

func (p *Provider) Dialect() string {
	return "postgres"
}

func (p *Provider) DB() *sql.DB {
	return p.db
}

func (p *Provider) SQLX() *sqlx.DB {
	return p.sqlxDB
}

func (p *Provider) Transactor() store.Transactor {
	return p.transactor
}

func (p *Provider) Configured() bool {
	return p.cfg.Configured()
}

func (p *Provider) Close() error {
	return closeDB(p.db)
}
