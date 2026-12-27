CREATE TABLE rbac_users (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  username varchar(64) NOT NULL UNIQUE CHECK (username ~ '^[a-z0-9][a-z0-9_.-]{2,63}$'),
  display_name varchar(128) NOT NULL DEFAULT '',
  password_hash text NOT NULL,
  enabled boolean NOT NULL DEFAULT true,
  version bigint NOT NULL DEFAULT 1,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE rbac_roles (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code varchar(64) NOT NULL UNIQUE CHECK (code ~ '^[a-z][a-z0-9_.:-]{1,63}$'),
  name varchar(128) NOT NULL,
  description varchar(1024) NOT NULL DEFAULT '',
  enabled boolean NOT NULL DEFAULT true,
  builtin boolean NOT NULL DEFAULT false,
  version bigint NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE rbac_permissions (LIKE rbac_roles INCLUDING ALL);

CREATE TABLE rbac_user_roles (
  user_id uuid NOT NULL REFERENCES rbac_users(id) ON DELETE CASCADE,
  role_id uuid NOT NULL REFERENCES rbac_roles(id) ON DELETE RESTRICT,
  PRIMARY KEY (user_id, role_id)
);
CREATE INDEX ON rbac_user_roles (role_id);

CREATE TABLE rbac_role_permissions (
  role_id uuid NOT NULL REFERENCES rbac_roles(id) ON DELETE CASCADE,
  permission_id uuid NOT NULL REFERENCES rbac_permissions(id) ON DELETE RESTRICT,
  PRIMARY KEY (role_id, permission_id)
);
CREATE INDEX ON rbac_role_permissions (permission_id);

CREATE TABLE rbac_sessions (
  token_hash text PRIMARY KEY,
  user_id uuid NOT NULL REFERENCES rbac_users(id) ON DELETE CASCADE,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON rbac_sessions (user_id);
CREATE INDEX ON rbac_sessions (expires_at);

CREATE TABLE rbac_login_attempts (
  username varchar(64) PRIMARY KEY,
  failures integer NOT NULL DEFAULT 0,
  window_start timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE rbac_audit_logs (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  actor_id uuid REFERENCES rbac_users(id),
  action text NOT NULL,
  target_id text NOT NULL DEFAULT '',
  request_id text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON rbac_audit_logs (created_at DESC, id DESC);

INSERT INTO rbac_roles (code, name, builtin) VALUES ('superadmin', '超级管理员', true);
INSERT INTO rbac_permissions (code, name, builtin) VALUES
  ('rbac.users.read', '查看用户', true),
  ('rbac.users.write', '管理用户及用户角色', true),
  ('rbac.roles.read', '查看角色', true),
  ('rbac.roles.write', '管理角色及角色权限', true),
  ('rbac.permissions.read', '查看权限', true),
  ('rbac.permissions.write', '管理权限', true),
  ('rbac.audit.read', '查看授权审计', true);
INSERT INTO rbac_role_permissions (role_id, permission_id)
SELECT r.id, p.id FROM rbac_roles r CROSS JOIN rbac_permissions p WHERE r.code = 'superadmin';
