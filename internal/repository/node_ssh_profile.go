package repository

import (
	"context"
	"errors"

	"aero-kube/internal/model"

	"github.com/jackc/pgx/v5"
)

// ErrNodeSSHProfileNotFound 表示该节点尚未保存 SSH 连接配置。
var ErrNodeSSHProfileNotFound = errors.New("node ssh profile not found")

// GetNodeSSHProfile 查询指定集群节点保存的加密 SSH 配置。
func (r *ClusterRepository) GetNodeSSHProfile(ctx context.Context, clusterID, nodeName string) (model.NodeSSHProfileRecord, error) {
	var rec model.NodeSSHProfileRecord
	err := r.pool.QueryRow(ctx, `
		SELECT cluster_id::text, node_name, host, port, username, auth_type,
		       secret_encrypted, passphrase_encrypted, host_key_fingerprint, updated_by::text, created_at, updated_at
		FROM cluster_node_ssh_profiles
		WHERE cluster_id = $1::uuid AND node_name = $2
	`, clusterID, nodeName).Scan(
		&rec.ClusterID,
		&rec.NodeName,
		&rec.Host,
		&rec.Port,
		&rec.Username,
		&rec.AuthType,
		&rec.SecretEncrypted,
		&rec.PassphraseEncrypted,
		&rec.HostKeyFingerprint,
		&rec.UpdatedBy,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.NodeSSHProfileRecord{}, ErrNodeSSHProfileNotFound
		}
		return model.NodeSSHProfileRecord{}, err
	}
	return rec, nil
}

// UpsertNodeSSHProfile 保存或更新指定集群节点的加密 SSH 配置。
func (r *ClusterRepository) UpsertNodeSSHProfile(ctx context.Context, rec model.NodeSSHProfileRecord) error {
	var updatedBy any
	if user, ok := model.UserFromContext(ctx); ok && user.UserID != "" {
		updatedBy = user.UserID
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO cluster_node_ssh_profiles (
			cluster_id, node_name, host, port, username, auth_type,
			secret_encrypted, passphrase_encrypted, host_key_fingerprint, updated_by
		) VALUES (
			$1::uuid, $2, $3, $4, $5, $6, $7, $8, $9, $10::uuid
		)
		ON CONFLICT (cluster_id, node_name) DO UPDATE SET
			host = EXCLUDED.host,
			port = EXCLUDED.port,
			username = EXCLUDED.username,
			auth_type = EXCLUDED.auth_type,
			secret_encrypted = EXCLUDED.secret_encrypted,
			passphrase_encrypted = EXCLUDED.passphrase_encrypted,
			host_key_fingerprint = CASE
				WHEN EXCLUDED.host_key_fingerprint <> '' THEN EXCLUDED.host_key_fingerprint
				ELSE cluster_node_ssh_profiles.host_key_fingerprint
			END,
			updated_by = EXCLUDED.updated_by,
			updated_at = NOW()
	`, rec.ClusterID, rec.NodeName, rec.Host, rec.Port, rec.Username, rec.AuthType,
		rec.SecretEncrypted, rec.PassphraseEncrypted, rec.HostKeyFingerprint, updatedBy)
	return err
}

// DeleteNodeSSHProfile 清除指定集群节点已保存的 SSH 配置与密文凭证。
func (r *ClusterRepository) DeleteNodeSSHProfile(ctx context.Context, clusterID, nodeName string) error {
	_, err := r.pool.Exec(ctx, `
		DELETE FROM cluster_node_ssh_profiles
		WHERE cluster_id = $1::uuid AND node_name = $2
	`, clusterID, nodeName)
	return err
}
