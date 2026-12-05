package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound = errors.New("record not found")
	ErrConflict = errors.New("conflict")
)

// Store 封装独立 aero_kube_ai 数据库的全部读写操作。
type Store struct {
	pool *pgxpool.Pool
}

func New(ctx context.Context, dsn string, maxConns, minConns int32) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database dsn: %w", err)
	}
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	if minConns >= 0 {
		cfg.MinConns = minConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect ai database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping ai database: %w", err)
	}
	return &Store{pool: pool}, nil
}

func Migrate(dsn, migrationsDir string) error {
	absDir, err := filepath.Abs(migrationsDir)
	if err != nil {
		return err
	}
	m, err := migrate.New("file://"+filepath.ToSlash(absDir), dsn)
	if err != nil {
		return fmt.Errorf("init ai migrations: %w", err)
	}
	defer func() {
		_, _ = m.Close()
	}()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("run ai migrations: %w", err)
	}
	return nil
}

func (s *Store) Close() {
	if s != nil && s.pool != nil {
		s.pool.Close()
	}
}

func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.pool == nil {
		return errors.New("store not initialized")
	}
	return s.pool.Ping(ctx)
}

// ======================== Model Configs ========================

func (s *Store) ListModelConfigs(ctx context.Context) ([]ModelConfig, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, name, protocol, base_url, model_name, api_key_encrypted,
		       temperature, context_window, max_output_tokens, is_default, enabled, COALESCE(updated_by::text, ''), created_at, updated_at
		FROM ai_model_configs
		ORDER BY is_default DESC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ModelConfig, 0)
	for rows.Next() {
		var m ModelConfig
		if err := rows.Scan(
			&m.ID, &m.Name, &m.Protocol, &m.BaseURL, &m.ModelName, &m.APIKeyEncrypted,
			&m.Temperature, &m.ContextWindow, &m.MaxOutputTokens, &m.IsDefault, &m.Enabled, &m.UpdatedBy, &m.CreatedAt, &m.UpdatedAt,
		); err != nil {
			return nil, err
		}
		m.HasAPIKey = len(m.APIKeyEncrypted) > 0
		if m.HasAPIKey {
			m.APIKeyMasked = "sk-••••••••"
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetModelConfig(ctx context.Context, id string) (ModelConfig, error) {
	var m ModelConfig
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, name, protocol, base_url, model_name, api_key_encrypted,
		       temperature, context_window, max_output_tokens, is_default, enabled, COALESCE(updated_by::text, ''), created_at, updated_at
		FROM ai_model_configs
		WHERE id = $1::uuid
	`, id).Scan(
		&m.ID, &m.Name, &m.Protocol, &m.BaseURL, &m.ModelName, &m.APIKeyEncrypted,
		&m.Temperature, &m.ContextWindow, &m.MaxOutputTokens, &m.IsDefault, &m.Enabled, &m.UpdatedBy, &m.CreatedAt, &m.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, err
	}
	m.HasAPIKey = len(m.APIKeyEncrypted) > 0
	if m.HasAPIKey {
		m.APIKeyMasked = "sk-••••••••"
	}
	return m, nil
}

func (s *Store) GetActiveModelConfig(ctx context.Context, preferredID string) (ModelConfig, error) {
	if strings.TrimSpace(preferredID) != "" {
		m, err := s.GetModelConfig(ctx, preferredID)
		if err == nil && m.Enabled {
			return m, nil
		}
	}
	var m ModelConfig
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, name, protocol, base_url, model_name, api_key_encrypted,
		       temperature, context_window, max_output_tokens, is_default, enabled, COALESCE(updated_by::text, ''), created_at, updated_at
		FROM ai_model_configs
		WHERE enabled = true
		ORDER BY is_default DESC, created_at ASC
		LIMIT 1
	`).Scan(
		&m.ID, &m.Name, &m.Protocol, &m.BaseURL, &m.ModelName, &m.APIKeyEncrypted,
		&m.Temperature, &m.ContextWindow, &m.MaxOutputTokens, &m.IsDefault, &m.Enabled, &m.UpdatedBy, &m.CreatedAt, &m.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, err
	}
	m.HasAPIKey = len(m.APIKeyEncrypted) > 0
	if m.HasAPIKey {
		m.APIKeyMasked = "sk-••••••••"
	}
	return m, nil
}

func (s *Store) CreateModelConfig(ctx context.Context, m ModelConfig) (ModelConfig, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ModelConfig{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if m.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE ai_model_configs SET is_default = false WHERE is_default = true`); err != nil {
			return ModelConfig{}, err
		}
	}
	var created ModelConfig
	err = tx.QueryRow(ctx, `
		INSERT INTO ai_model_configs (
			name, protocol, base_url, model_name, api_key_encrypted, temperature, context_window, max_output_tokens, is_default, enabled, updated_by
		) VALUES ($1, 'openai', $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, '')::uuid)
		RETURNING id::text, name, protocol, base_url, model_name, api_key_encrypted,
		          temperature, context_window, max_output_tokens, is_default, enabled, COALESCE(updated_by::text, ''), created_at, updated_at
	`, m.Name, m.BaseURL, m.ModelName, m.APIKeyEncrypted, m.Temperature, m.ContextWindow, m.MaxOutputTokens, m.IsDefault, m.Enabled, m.UpdatedBy).Scan(
		&created.ID, &created.Name, &created.Protocol, &created.BaseURL, &created.ModelName, &created.APIKeyEncrypted,
		&created.Temperature, &created.ContextWindow, &created.MaxOutputTokens, &created.IsDefault, &created.Enabled, &created.UpdatedBy, &created.CreatedAt, &created.UpdatedAt,
	)
	if err != nil {
		return ModelConfig{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ModelConfig{}, err
	}
	created.HasAPIKey = len(created.APIKeyEncrypted) > 0
	if created.HasAPIKey {
		created.APIKeyMasked = "sk-••••••••"
	}
	return created, nil
}

func (s *Store) UpdateModelConfig(ctx context.Context, m ModelConfig, replaceAPIKey bool) (ModelConfig, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ModelConfig{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if m.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE ai_model_configs SET is_default = false WHERE is_default = true AND id <> $1::uuid`, m.ID); err != nil {
			return ModelConfig{}, err
		}
	}

	var updated ModelConfig
	if replaceAPIKey {
		err = tx.QueryRow(ctx, `
			UPDATE ai_model_configs
			SET name = $2, base_url = $3, model_name = $4, api_key_encrypted = $5,
			    temperature = $6, context_window = $7, max_output_tokens = $8, is_default = $9, enabled = $10,
			    updated_by = NULLIF($11, '')::uuid, updated_at = now()
			WHERE id = $1::uuid
			RETURNING id::text, name, protocol, base_url, model_name, api_key_encrypted,
			          temperature, context_window, max_output_tokens, is_default, enabled, COALESCE(updated_by::text, ''), created_at, updated_at
		`, m.ID, m.Name, m.BaseURL, m.ModelName, m.APIKeyEncrypted, m.Temperature, m.ContextWindow, m.MaxOutputTokens, m.IsDefault, m.Enabled, m.UpdatedBy).Scan(
			&updated.ID, &updated.Name, &updated.Protocol, &updated.BaseURL, &updated.ModelName, &updated.APIKeyEncrypted,
			&updated.Temperature, &updated.ContextWindow, &updated.MaxOutputTokens, &updated.IsDefault, &updated.Enabled, &updated.UpdatedBy, &updated.CreatedAt, &updated.UpdatedAt,
		)
	} else {
		err = tx.QueryRow(ctx, `
			UPDATE ai_model_configs
			SET name = $2, base_url = $3, model_name = $4,
			    temperature = $5, context_window = $6, max_output_tokens = $7, is_default = $8, enabled = $9,
			    updated_by = NULLIF($10, '')::uuid, updated_at = now()
			WHERE id = $1::uuid
			RETURNING id::text, name, protocol, base_url, model_name, api_key_encrypted,
			          temperature, context_window, max_output_tokens, is_default, enabled, COALESCE(updated_by::text, ''), created_at, updated_at
		`, m.ID, m.Name, m.BaseURL, m.ModelName, m.Temperature, m.ContextWindow, m.MaxOutputTokens, m.IsDefault, m.Enabled, m.UpdatedBy).Scan(
			&updated.ID, &updated.Name, &updated.Protocol, &updated.BaseURL, &updated.ModelName, &updated.APIKeyEncrypted,
			&updated.Temperature, &updated.ContextWindow, &updated.MaxOutputTokens, &updated.IsDefault, &updated.Enabled, &updated.UpdatedBy, &updated.CreatedAt, &updated.UpdatedAt,
		)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ModelConfig{}, ErrNotFound
	}
	if err != nil {
		return ModelConfig{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ModelConfig{}, err
	}
	updated.HasAPIKey = len(updated.APIKeyEncrypted) > 0
	if updated.HasAPIKey {
		updated.APIKeyMasked = "sk-••••••••"
	}
	return updated, nil
}

func (s *Store) DeleteModelConfig(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM ai_model_configs WHERE id = $1::uuid`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ======================== Policy Config ========================

func (s *Store) GetPolicyConfig(ctx context.Context) (PolicyConfig, error) {
	var p PolicyConfig
	err := s.pool.QueryRow(ctx, `
		SELECT id, default_mode, max_allowed_mode, prod_max_mode,
		       require_approval_for_destructive, max_steps_per_run, max_writes_per_run,
		       approval_ttl_seconds, COALESCE(updated_by::text, ''), updated_at
		FROM ai_policy_configs
		WHERE id = 'default'
	`).Scan(
		&p.ID, &p.DefaultMode, &p.MaxAllowedMode, &p.ProdMaxMode,
		&p.RequireApprovalForDestructive, &p.MaxStepsPerRun, &p.MaxWritesPerRun,
		&p.ApprovalTTLSeconds, &p.UpdatedBy, &p.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return PolicyConfig{
			ID:                            "default",
			DefaultMode:                   ModeApproval,
			MaxAllowedMode:                ModeFull,
			ProdMaxMode:                   ModeApproval,
			RequireApprovalForDestructive: true,
			MaxStepsPerRun:                0,
			MaxWritesPerRun:               5,
			ApprovalTTLSeconds:            0,
		}, nil
	}
	return p, err
}

func (s *Store) UpdatePolicyConfig(ctx context.Context, p PolicyConfig) (PolicyConfig, error) {
	var out PolicyConfig
	err := s.pool.QueryRow(ctx, `
		INSERT INTO ai_policy_configs (
			id, default_mode, max_allowed_mode, prod_max_mode,
			require_approval_for_destructive, max_steps_per_run, max_writes_per_run,
			approval_ttl_seconds, updated_by, updated_at
		) VALUES ('default', $1, $2, $3, $4, $5, $6, $7, NULLIF($8, '')::uuid, now())
		ON CONFLICT (id) DO UPDATE SET
			default_mode = EXCLUDED.default_mode,
			max_allowed_mode = EXCLUDED.max_allowed_mode,
			prod_max_mode = EXCLUDED.prod_max_mode,
			require_approval_for_destructive = EXCLUDED.require_approval_for_destructive,
			max_steps_per_run = EXCLUDED.max_steps_per_run,
			max_writes_per_run = EXCLUDED.max_writes_per_run,
			approval_ttl_seconds = EXCLUDED.approval_ttl_seconds,
			updated_by = EXCLUDED.updated_by,
			updated_at = now()
		RETURNING id, default_mode, max_allowed_mode, prod_max_mode,
		          require_approval_for_destructive, max_steps_per_run, max_writes_per_run,
		          approval_ttl_seconds, COALESCE(updated_by::text, ''), updated_at
	`, p.DefaultMode, p.MaxAllowedMode, p.ProdMaxMode, p.RequireApprovalForDestructive,
		p.MaxStepsPerRun, p.MaxWritesPerRun, p.ApprovalTTLSeconds, p.UpdatedBy).Scan(
		&out.ID, &out.DefaultMode, &out.MaxAllowedMode, &out.ProdMaxMode,
		&out.RequireApprovalForDestructive, &out.MaxStepsPerRun, &out.MaxWritesPerRun,
		&out.ApprovalTTLSeconds, &out.UpdatedBy, &out.UpdatedAt,
	)
	return out, err
}

// ======================== Sessions & Messages ========================

func (s *Store) ListSessions(ctx context.Context, userID string, limit int) ([]Session, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, user_id::text, username, title, execution_mode,
		       COALESCE(model_config_id::text, ''), context_cluster_id, context_namespace,
		       last_run_status, created_at, updated_at
		FROM ai_sessions
		WHERE user_id = $1::uuid AND deleted_at IS NULL
		ORDER BY updated_at DESC
		LIMIT $2
	`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Session, 0)
	for rows.Next() {
		var item Session
		if err := rows.Scan(
			&item.ID, &item.UserID, &item.Username, &item.Title, &item.ExecutionMode,
			&item.ModelConfigID, &item.ContextClusterID, &item.ContextNamespace,
			&item.LastRunStatus, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) CreateSession(ctx context.Context, in Session) (Session, error) {
	var out Session
	err := s.pool.QueryRow(ctx, `
		INSERT INTO ai_sessions (
			user_id, username, title, execution_mode, model_config_id, context_cluster_id, context_namespace
		) VALUES ($1::uuid, $2, $3, $4, NULLIF($5, '')::uuid, $6, $7)
		RETURNING id::text, user_id::text, username, title, execution_mode,
		          COALESCE(model_config_id::text, ''), context_cluster_id, context_namespace,
		          last_run_status, created_at, updated_at
	`, in.UserID, in.Username, in.Title, in.ExecutionMode, in.ModelConfigID, in.ContextClusterID, in.ContextNamespace).Scan(
		&out.ID, &out.UserID, &out.Username, &out.Title, &out.ExecutionMode,
		&out.ModelConfigID, &out.ContextClusterID, &out.ContextNamespace,
		&out.LastRunStatus, &out.CreatedAt, &out.UpdatedAt,
	)
	return out, err
}

func (s *Store) GetSession(ctx context.Context, sessionID, userID string) (Session, error) {
	var out Session
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, user_id::text, username, title, execution_mode,
		       COALESCE(model_config_id::text, ''), context_cluster_id, context_namespace,
		       last_run_status, created_at, updated_at
		FROM ai_sessions
		WHERE id = $1::uuid AND user_id = $2::uuid AND deleted_at IS NULL
	`, sessionID, userID).Scan(
		&out.ID, &out.UserID, &out.Username, &out.Title, &out.ExecutionMode,
		&out.ModelConfigID, &out.ContextClusterID, &out.ContextNamespace,
		&out.LastRunStatus, &out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}
	return out, err
}

func (s *Store) UpdateSession(ctx context.Context, sessionID, userID string, title, mode, clusterID, namespace *string) (Session, error) {
	cur, err := s.GetSession(ctx, sessionID, userID)
	if err != nil {
		return Session{}, err
	}
	if title != nil {
		cur.Title = strings.TrimSpace(*title)
	}
	if mode != nil {
		cur.ExecutionMode = *mode
	}
	if clusterID != nil {
		cur.ContextClusterID = strings.TrimSpace(*clusterID)
	}
	if namespace != nil {
		cur.ContextNamespace = strings.TrimSpace(*namespace)
	}
	var out Session
	err = s.pool.QueryRow(ctx, `
		UPDATE ai_sessions
		SET title = $3, execution_mode = $4, context_cluster_id = $5, context_namespace = $6, updated_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid AND deleted_at IS NULL
		RETURNING id::text, user_id::text, username, title, execution_mode,
		          COALESCE(model_config_id::text, ''), context_cluster_id, context_namespace,
		          last_run_status, created_at, updated_at
	`, sessionID, userID, cur.Title, cur.ExecutionMode, cur.ContextClusterID, cur.ContextNamespace).Scan(
		&out.ID, &out.UserID, &out.Username, &out.Title, &out.ExecutionMode,
		&out.ModelConfigID, &out.ContextClusterID, &out.ContextNamespace,
		&out.LastRunStatus, &out.CreatedAt, &out.UpdatedAt,
	)
	return out, err
}

func (s *Store) SetSessionRunStatus(ctx context.Context, sessionID, status string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE ai_sessions SET last_run_status = $2, updated_at = now() WHERE id = $1::uuid
	`, sessionID, status)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, sessionID, userID string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE ai_sessions SET deleted_at = now(), updated_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid AND deleted_at IS NULL
	`, sessionID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) AppendMessage(ctx context.Context, msg Message) (Message, error) {
	var out Message
	err := s.pool.QueryRow(ctx, `
		INSERT INTO ai_messages (session_id, run_id, role, content, tool_calls, tool_result)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, $3, $4, $5, $6)
		RETURNING id, session_id::text, COALESCE(run_id::text, ''), role, content, tool_calls, tool_result, created_at
	`, msg.SessionID, msg.RunID, msg.Role, msg.Content, nullableJSON(msg.ToolCalls), nullableJSON(msg.ToolResult)).Scan(
		&out.ID, &out.SessionID, &out.RunID, &out.Role, &out.Content, &out.ToolCalls, &out.ToolResult, &out.CreatedAt,
	)
	if err == nil {
		_, _ = s.pool.Exec(ctx, `UPDATE ai_sessions SET updated_at = now() WHERE id = $1::uuid`, msg.SessionID)
	}
	return out, err
}

func (s *Store) ListMessages(ctx context.Context, sessionID string) ([]Message, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, session_id::text, COALESCE(run_id::text, ''), role, content, tool_calls, tool_result, created_at
		FROM ai_messages
		WHERE session_id = $1::uuid
		ORDER BY id ASC
	`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Message, 0)
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.SessionID, &m.RunID, &m.Role, &m.Content, &m.ToolCalls, &m.ToolResult, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ======================== Runs & Run Events ========================

func (s *Store) CreateRun(ctx context.Context, sessionID, userID, mode string) (Run, error) {
	var r Run
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return r, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 行级锁串行化同一会话的 Run 创建，避免多副本或并发点击导致同会话同时运行多个 Run
	var lockedID string
	if err := tx.QueryRow(ctx, `
		SELECT id::text
		FROM ai_sessions
		WHERE id = $1::uuid AND user_id = $2::uuid
		FOR UPDATE
	`, sessionID, userID).Scan(&lockedID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return r, ErrNotFound
		}
		return r, err
	}

	var hasRunning bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM ai_runs
			WHERE session_id = $1::uuid AND status = $2
		)
	`, sessionID, RunStatusRunning).Scan(&hasRunning); err != nil {
		return r, err
	}
	if hasRunning {
		return r, ErrConflict
	}

	if err := tx.QueryRow(ctx, `
		INSERT INTO ai_runs (session_id, user_id, execution_mode, status)
		VALUES ($1::uuid, $2::uuid, $3, $4)
		RETURNING id::text, session_id::text, user_id::text, execution_mode, status,
		          error_message, step_count, write_count, started_at, finished_at
	`, sessionID, userID, mode, RunStatusRunning).Scan(
		&r.ID, &r.SessionID, &r.UserID, &r.ExecutionMode, &r.Status,
		&r.ErrorMessage, &r.StepCount, &r.WriteCount, &r.StartedAt, &r.FinishedAt,
	); err != nil {
		return r, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE ai_sessions
		SET last_run_status = $2, updated_at = now()
		WHERE id = $1::uuid
	`, sessionID, RunStatusRunning); err != nil {
		return r, err
	}
	if err := tx.Commit(ctx); err != nil {
		return r, err
	}
	return r, nil
}

func (s *Store) GetRun(ctx context.Context, runID, userID string) (Run, error) {
	var r Run
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, session_id::text, user_id::text, execution_mode, status,
		       error_message, step_count, write_count, started_at, finished_at
		FROM ai_runs
		WHERE id = $1::uuid AND user_id = $2::uuid
	`, runID, userID).Scan(
		&r.ID, &r.SessionID, &r.UserID, &r.ExecutionMode, &r.Status,
		&r.ErrorMessage, &r.StepCount, &r.WriteCount, &r.StartedAt, &r.FinishedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

func (s *Store) UpdateRunStatus(ctx context.Context, runID, sessionID, status, errMsg string, steps, writes int) error {
	finished := status == RunStatusCompleted || status == RunStatusFailed || status == RunStatusCancelled
	if finished {
		_, err := s.pool.Exec(ctx, `
			UPDATE ai_runs
			SET status = $2, error_message = $3, step_count = $4, write_count = $5, finished_at = now()
			WHERE id = $1::uuid
		`, runID, status, errMsg, steps, writes)
		if err != nil {
			return err
		}
	} else {
		_, err := s.pool.Exec(ctx, `
			UPDATE ai_runs
			SET status = $2, error_message = $3, step_count = $4, write_count = $5
			WHERE id = $1::uuid
		`, runID, status, errMsg, steps, writes)
		if err != nil {
			return err
		}
	}
	return s.SetSessionRunStatus(ctx, sessionID, status)
}

// FailOrphanedRunningRuns 在 ai-agent 服务启动时将崩溃前残留的孤立 running 任务统一标记为 failed。
func (s *Store) FailOrphanedRunningRuns(ctx context.Context) (int64, error) {
	rows, err := s.pool.Query(ctx, `
		UPDATE ai_runs
		SET status = $1,
		    error_message = 'AI 服务实例已重启，上次运行被中断',
		    finished_at = now()
		WHERE status = $2
		RETURNING session_id::text
	`, RunStatusFailed, RunStatusRunning)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	seenSessions := make(map[string]struct{})
	var count int64
	for rows.Next() {
		var sid string
		if scanErr := rows.Scan(&sid); scanErr != nil {
			return count, scanErr
		}
		count++
		seenSessions[sid] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return count, err
	}
	for sid := range seenSessions {
		_ = s.SetSessionRunStatus(ctx, sid, RunStatusFailed)
	}
	return count, nil
}

func (s *Store) ListActiveRuns(ctx context.Context, userID string) ([]Run, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, session_id::text, user_id::text, execution_mode, status,
		       error_message, step_count, write_count, started_at, finished_at
		FROM ai_runs
		WHERE user_id = $1::uuid AND status IN ('running', 'waiting_approval')
		ORDER BY started_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Run, 0)
	for rows.Next() {
		var r Run
		if err := rows.Scan(
			&r.ID, &r.SessionID, &r.UserID, &r.ExecutionMode, &r.Status,
			&r.ErrorMessage, &r.StepCount, &r.WriteCount, &r.StartedAt, &r.FinishedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) AppendRunEvent(ctx context.Context, runID string, seq int, eventType string, payload any) (RunEvent, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return RunEvent{}, err
	}
	var ev RunEvent
	err = s.pool.QueryRow(ctx, `
		INSERT INTO ai_run_events (run_id, seq, event_type, payload)
		VALUES ($1::uuid, $2, $3, $4::jsonb)
		RETURNING id, run_id::text, seq, event_type, payload, created_at
	`, runID, seq, eventType, string(raw)).Scan(
		&ev.ID, &ev.RunID, &ev.Seq, &ev.EventType, &ev.Payload, &ev.CreatedAt,
	)
	return ev, err
}

func (s *Store) ListRunEventsAfter(ctx context.Context, runID string, afterSeq int) ([]RunEvent, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, run_id::text, seq, event_type, payload, created_at
		FROM ai_run_events
		WHERE run_id = $1::uuid AND seq > $2
		ORDER BY seq ASC
	`, runID, afterSeq)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]RunEvent, 0)
	for rows.Next() {
		var ev RunEvent
		if err := rows.Scan(&ev.ID, &ev.RunID, &ev.Seq, &ev.EventType, &ev.Payload, &ev.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// ======================== Approvals ========================

func (s *Store) CreateApproval(ctx context.Context, a Approval) (Approval, error) {
	var out Approval
	err := s.pool.QueryRow(ctx, `
		INSERT INTO ai_approvals (
			session_id, run_id, user_id, tool_call_id, tool_name, risk_level,
			cluster_id, namespace, summary, args, args_hash, dry_run_preview, status, expires_at
		) VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, $8, $9, $10::jsonb, $11, $12, 'pending', $13)
		RETURNING id::text, session_id::text, run_id::text, user_id::text, tool_call_id, tool_name,
		          risk_level, cluster_id, namespace, summary, args, args_hash, dry_run_preview,
		          status, decision_reason, decided_at, expires_at, created_at
	`, a.SessionID, a.RunID, a.UserID, a.ToolCallID, a.ToolName, a.RiskLevel,
		a.ClusterID, a.Namespace, a.Summary, string(a.Args), a.ArgsHash, a.DryRunPreview, a.ExpiresAt).Scan(
		&out.ID, &out.SessionID, &out.RunID, &out.UserID, &out.ToolCallID, &out.ToolName,
		&out.RiskLevel, &out.ClusterID, &out.Namespace, &out.Summary, &out.Args, &out.ArgsHash,
		&out.DryRunPreview, &out.Status, &out.DecisionReason, &out.DecidedAt, &out.ExpiresAt, &out.CreatedAt,
	)
	return out, err
}

func (s *Store) GetApproval(ctx context.Context, approvalID, userID string) (Approval, error) {
	var out Approval
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, session_id::text, run_id::text, user_id::text, tool_call_id, tool_name,
		       risk_level, cluster_id, namespace, summary, args, args_hash, dry_run_preview,
		       status, decision_reason, decided_at, expires_at, created_at
		FROM ai_approvals
		WHERE id = $1::uuid AND user_id = $2::uuid
	`, approvalID, userID).Scan(
		&out.ID, &out.SessionID, &out.RunID, &out.UserID, &out.ToolCallID, &out.ToolName,
		&out.RiskLevel, &out.ClusterID, &out.Namespace, &out.Summary, &out.Args, &out.ArgsHash,
		&out.DryRunPreview, &out.Status, &out.DecisionReason, &out.DecidedAt, &out.ExpiresAt, &out.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}
	return out, err
}

func (s *Store) ListApprovalsBySession(ctx context.Context, sessionID, userID string) ([]Approval, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, session_id::text, run_id::text, user_id::text, tool_call_id, tool_name,
		       risk_level, cluster_id, namespace, summary, args, args_hash, dry_run_preview,
		       status, decision_reason, decided_at, expires_at, created_at
		FROM ai_approvals
		WHERE session_id = $1::uuid AND user_id = $2::uuid
		ORDER BY created_at ASC
	`, sessionID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Approval, 0)
	for rows.Next() {
		var a Approval
		if err := rows.Scan(
			&a.ID, &a.SessionID, &a.RunID, &a.UserID, &a.ToolCallID, &a.ToolName,
			&a.RiskLevel, &a.ClusterID, &a.Namespace, &a.Summary, &a.Args, &a.ArgsHash,
			&a.DryRunPreview, &a.Status, &a.DecisionReason, &a.DecidedAt, &a.ExpiresAt, &a.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) ListPendingApprovals(ctx context.Context, userID string) ([]Approval, error) {
	_, _ = s.pool.Exec(ctx, `
		UPDATE ai_approvals SET status = 'expired'
		WHERE user_id = $1::uuid AND status = 'pending' AND expires_at IS NOT NULL AND expires_at < now()
	`, userID)
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, session_id::text, run_id::text, user_id::text, tool_call_id, tool_name,
		       risk_level, cluster_id, namespace, summary, args, args_hash, dry_run_preview,
		       status, decision_reason, decided_at, expires_at, created_at
		FROM ai_approvals
		WHERE user_id = $1::uuid AND status = 'pending'
		ORDER BY created_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Approval, 0)
	for rows.Next() {
		var a Approval
		if err := rows.Scan(
			&a.ID, &a.SessionID, &a.RunID, &a.UserID, &a.ToolCallID, &a.ToolName,
			&a.RiskLevel, &a.ClusterID, &a.Namespace, &a.Summary, &a.Args, &a.ArgsHash,
			&a.DryRunPreview, &a.Status, &a.DecisionReason, &a.DecidedAt, &a.ExpiresAt, &a.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) DecideApproval(ctx context.Context, approvalID, userID, status, reason string) (Approval, error) {
	var out Approval
	err := s.pool.QueryRow(ctx, `
		UPDATE ai_approvals
		SET status = $3, decision_reason = $4, decided_at = now()
		WHERE id = $1::uuid AND user_id = $2::uuid AND status = 'pending' AND (expires_at IS NULL OR expires_at >= now())
		RETURNING id::text, session_id::text, run_id::text, user_id::text, tool_call_id, tool_name,
		          risk_level, cluster_id, namespace, summary, args, args_hash, dry_run_preview,
		          status, decision_reason, decided_at, expires_at, created_at
	`, approvalID, userID, status, reason).Scan(
		&out.ID, &out.SessionID, &out.RunID, &out.UserID, &out.ToolCallID, &out.ToolName,
		&out.RiskLevel, &out.ClusterID, &out.Namespace, &out.Summary, &out.Args, &out.ArgsHash,
		&out.DryRunPreview, &out.Status, &out.DecisionReason, &out.DecidedAt, &out.ExpiresAt, &out.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrConflict
	}
	return out, err
}

func (s *Store) MarkApprovalStatus(ctx context.Context, approvalID, status, reason string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE ai_approvals SET status = $2, decision_reason = CASE WHEN $3 <> '' THEN $3 ELSE decision_reason END
		WHERE id = $1::uuid
	`, approvalID, status, reason)
	return err
}

func nullableJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

var _ = time.Now
