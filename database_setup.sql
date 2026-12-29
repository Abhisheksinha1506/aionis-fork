-- Complete Database Setup Script for Aionis System
-- This script matches the actual schema expected by the BUN ORM models
-- Based on internal/memory/schema.go and internal/orchestrator models

-- ===============================================
-- CONTROL-PLANE SCHEMA (Multi-Tenant Orgs, Projects, API Keys)
-- ===============================================

CREATE TABLE IF NOT EXISTS organizations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(255) NOT NULL,
    slug VARCHAR(255) NOT NULL UNIQUE,
    owner_email VARCHAR(255) NULL,
    plan_tier VARCHAR(50) NOT NULL DEFAULT 'oss',
    billing_provider VARCHAR(50) NULL,
    billing_customer_id VARCHAR(255) NULL,
    billing_subscription_id VARCHAR(255) NULL,
    billing_status VARCHAR(50) NULL,
    current_period_end TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS billing_webhook_events (
    event_id TEXT PRIMARY KEY,
    provider TEXT NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS projects (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name VARCHAR(255) NOT NULL,
    slug VARCHAR(255) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (org_id, slug)
);

CREATE TABLE IF NOT EXISTS project_settings (
    project_id UUID PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    openai_api_key_encrypted TEXT NULL,
    embedding_model VARCHAR(100) NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS project_api_keys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    key_prefix VARCHAR(32) NOT NULL,
    key_hash VARCHAR(128) NOT NULL UNIQUE,
    name VARCHAR(255) NOT NULL,
    scopes JSONB NOT NULL DEFAULT '["session:rw"]'::jsonb,
    agent_id VARCHAR(255) NULL, -- the only agent this key may act as; NULL allows every agent of the project
    last_used_at TIMESTAMPTZ NULL,
    revoked_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS project_usage_daily (
    project_id UUID NOT NULL,
    usage_date DATE NOT NULL DEFAULT CURRENT_DATE,
    messages_created BIGINT NOT NULL DEFAULT 0,
    episodes_created BIGINT NOT NULL DEFAULT 0,
    search_queries BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (project_id, usage_date)
);

-- Seed default OSS organization and project for single-tenant backward compatibility
INSERT INTO organizations (id, name, slug, plan_tier)
VALUES ('00000000-0000-0000-0000-000000000001', 'Default Organization', 'default', 'oss')
ON CONFLICT (id) DO NOTHING;

INSERT INTO projects (id, org_id, name, slug)
VALUES ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000001', 'Default Project', 'default')
ON CONFLICT (id) DO NOTHING;

-- ===============================================
-- ORCHESTRATOR SCHEMA (User/Session Management)
-- ===============================================

-- Users table (project-scoped)
CREATE TABLE IF NOT EXISTS users (
    uuid UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    user_id VARCHAR(255) NOT NULL,
    name VARCHAR(255) NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ NULL
);

-- Agent groups table (project-scoped)
CREATE TABLE IF NOT EXISTS agent_groups (
    id VARCHAR(255) NOT NULL,
    project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    name VARCHAR(255) NOT NULL,
    agent_ids JSONB DEFAULT '[]'::jsonb,
    description TEXT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    
    -- Constraints
    CONSTRAINT agent_group_id_not_empty CHECK (id != ''),
    CONSTRAINT agent_group_name_not_empty CHECK (name != ''),
    CONSTRAINT agent_group_ids_is_array CHECK (jsonb_typeof(agent_ids) = 'array'),
    PRIMARY KEY (project_id, id)
);

-- Agents table (project-scoped)
CREATE TABLE IF NOT EXISTS agents (
    id VARCHAR(255) NOT NULL,
    project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    name VARCHAR(255) NOT NULL,
    permission VARCHAR(10) NOT NULL DEFAULT 'r' CHECK (permission ~ '^[crud]+$'),
    description TEXT NULL,
    status VARCHAR(50) NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive', 'suspended')),
    guest BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    
    CONSTRAINT agent_id_not_empty CHECK (id != ''),
    CONSTRAINT agent_name_not_empty CHECK (name != ''),
    CONSTRAINT agent_permission_valid CHECK (permission ~ '^[crud]+$'),
    CONSTRAINT agent_status_valid CHECK (status IN ('active', 'inactive', 'suspended')),
    PRIMARY KEY (project_id, id)
);

-- Session types table (project-scoped)
CREATE TABLE IF NOT EXISTS session_types (
    id VARCHAR(255) NOT NULL,
    project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    name VARCHAR(255) NOT NULL,
    agent_group_ids JSONB DEFAULT '[]'::jsonb,
    description TEXT NULL,
    encryption VARCHAR(50) NOT NULL DEFAULT 'SHA256',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    
    CONSTRAINT session_type_id_not_empty CHECK (id != ''),
    CONSTRAINT session_type_name_not_empty CHECK (name != ''),
    CONSTRAINT session_type_agent_group_ids_is_array CHECK (jsonb_typeof(agent_group_ids) = 'array'),
    PRIMARY KEY (project_id, id)
);

-- Sessions table (project-scoped)
CREATE TABLE IF NOT EXISTS sessions (
    uuid VARCHAR(255) PRIMARY KEY,
    project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    session_id VARCHAR(255) NOT NULL,
    user_id VARCHAR(255) NOT NULL,
    session_type_id VARCHAR(255) NOT NULL,
    session_name VARCHAR(255) NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ NULL,
    
    CONSTRAINT session_id_not_empty CHECK (session_id != ''),
    CONSTRAINT session_user_id_not_empty CHECK (user_id != ''),
    CONSTRAINT session_type_id_not_empty CHECK (session_type_id != ''),
    
    -- Foreign key constraints
    FOREIGN KEY (project_id, session_type_id) REFERENCES session_types(project_id, id) ON DELETE CASCADE
);

-- Interaction logs table for monitoring (project-scoped)
CREATE TABLE IF NOT EXISTS agent_interaction_logs (
    id VARCHAR(255) PRIMARY KEY,
    project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    agent_id VARCHAR(255) NOT NULL,
    user_id VARCHAR(255) NOT NULL,
    session_id VARCHAR(255) NULL,
    operation VARCHAR(50) NOT NULL,
    endpoint VARCHAR(255) NULL,
    method VARCHAR(10) NULL,
    success BOOLEAN NOT NULL DEFAULT true,
    error_msg TEXT NULL,
    timestamp TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    request_data JSONB NULL,
    
    CONSTRAINT interaction_log_id_not_empty CHECK (id != ''),
    CONSTRAINT interaction_agent_id_not_empty CHECK (agent_id != ''),
    CONSTRAINT interaction_user_id_not_empty CHECK (user_id != ''),
    CONSTRAINT interaction_operation_not_empty CHECK (operation != '')
);

-- ===============================================
-- MEMORY/KNOWLEDGE SCHEMA (BUN ORM Models)
-- ===============================================

-- Messages table (project-scoped)
CREATE TABLE IF NOT EXISTS messages (
    uuid UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    session_id VARCHAR(255) NOT NULL,
    agent_id VARCHAR(255) NOT NULL,
    role VARCHAR(50) NOT NULL,
    role_type VARCHAR(50) NOT NULL,
    content TEXT NOT NULL,
    token_count INTEGER NOT NULL DEFAULT 0,
    metadata JSONB DEFAULT '{}'::jsonb,
    embedding VECTOR(384) NULL,
    embedding_model VARCHAR(255) NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ NULL,
    
    CONSTRAINT message_session_id_not_empty CHECK (session_id != ''),
    CONSTRAINT message_agent_id_not_empty CHECK (agent_id != ''),
    CONSTRAINT message_role_not_empty CHECK (role != ''),
    CONSTRAINT message_content_not_empty CHECK (content != '')
);

-- Facts table (project-scoped)
CREATE TABLE IF NOT EXISTS facts (
    uuid UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    content TEXT NOT NULL,
    agent_id VARCHAR(255) NOT NULL,
    rating DECIMAL(10,2) NOT NULL DEFAULT 0.0 CHECK (rating >= 0.0 AND rating <= 1.0),
    metadata JSONB DEFAULT '{}'::jsonb,
    embedding VECTOR(384) NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ NULL,
    
    CONSTRAINT fact_content_not_empty CHECK (content != ''),
    CONSTRAINT fact_agent_id_not_empty CHECK (agent_id != '')
);

-- Message embeddings table (project-scoped)
CREATE TABLE IF NOT EXISTS message_embeddings (
    uuid UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    message_uuid UUID NOT NULL UNIQUE,
    agent_id VARCHAR(255) NOT NULL,
    embedding VECTOR(384) NOT NULL,
    is_deleted BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ NULL
);

-- Fact embeddings table (project-scoped)
CREATE TABLE IF NOT EXISTS fact_embeddings (
    uuid UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001',
    fact_uuid UUID NOT NULL UNIQUE,
    agent_id VARCHAR(255) NOT NULL,
    embedding VECTOR(384) NOT NULL,
    is_deleted BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMPTZ NULL
);

-- ===============================================
-- IDEMPOTENT MULTI-TENANT MIGRATIONS (Existing Databases)
-- ===============================================

ALTER TABLE organizations ADD COLUMN IF NOT EXISTS owner_email VARCHAR(255) NULL;
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS billing_provider VARCHAR(50) NULL;
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS billing_customer_id VARCHAR(255) NULL;
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS billing_subscription_id VARCHAR(255) NULL;
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS billing_status VARCHAR(50) NULL;
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS current_period_end TIMESTAMPTZ NULL;
ALTER TABLE project_api_keys ADD COLUMN IF NOT EXISTS last_used_at TIMESTAMPTZ NULL;
ALTER TABLE project_api_keys ADD COLUMN IF NOT EXISTS agent_id VARCHAR(255) NULL;
ALTER TABLE messages ADD COLUMN IF NOT EXISTS embedding_model VARCHAR(255) NULL;
ALTER TABLE users ADD COLUMN IF NOT EXISTS project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001';
ALTER TABLE agent_groups ADD COLUMN IF NOT EXISTS project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001';
ALTER TABLE agents ADD COLUMN IF NOT EXISTS project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001';
ALTER TABLE session_types ADD COLUMN IF NOT EXISTS project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001';
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001';
ALTER TABLE agent_interaction_logs ADD COLUMN IF NOT EXISTS project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001';
ALTER TABLE messages ADD COLUMN IF NOT EXISTS project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001';
ALTER TABLE facts ADD COLUMN IF NOT EXISTS project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001';
ALTER TABLE message_embeddings ADD COLUMN IF NOT EXISTS project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001';
ALTER TABLE fact_embeddings ADD COLUMN IF NOT EXISTS project_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000001';

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_user_id_key;
ALTER TABLE sessions DROP CONSTRAINT IF EXISTS sessions_session_id_key;

-- Only active rows are unique, so the ID of a deleted user or session can be used again. The new indexes
-- are created before the old constraints are dropped, so duplicates are never possible in between.
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_project_user_active ON users(project_id, user_id) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS idx_sessions_project_session_active ON sessions(project_id, session_id) WHERE deleted_at IS NULL;
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_project_id_user_id_key;
ALTER TABLE sessions DROP CONSTRAINT IF EXISTS sessions_project_id_session_id_key;
DROP INDEX IF EXISTS idx_users_project_user_unique;
DROP INDEX IF EXISTS idx_sessions_project_session_unique;

-- Make agent, agent group and session type IDs unique per project instead of across all projects.
-- Runs as one statement, so a failure leaves the old keys in place.
DO $$
DECLARE
    tbl TEXT;
    old_key TEXT;
BEGIN
    FOR old_key IN
        SELECT conname FROM pg_constraint
        WHERE contype = 'f' AND conrelid = 'sessions'::regclass
          AND confrelid = 'session_types'::regclass AND array_length(conkey, 1) = 1
    LOOP
        EXECUTE format('ALTER TABLE sessions DROP CONSTRAINT %I', old_key);
    END LOOP;

    FOREACH tbl IN ARRAY ARRAY['agents', 'agent_groups', 'session_types'] LOOP
        SELECT conname INTO old_key FROM pg_constraint
        WHERE contype = 'p' AND conrelid = tbl::regclass AND array_length(conkey, 1) = 1;
        IF FOUND THEN
            EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I, ADD PRIMARY KEY (project_id, id)', tbl, old_key);
        END IF;
    END LOOP;

    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE contype = 'f' AND conrelid = 'sessions'::regclass AND confrelid = 'session_types'::regclass
    ) THEN
        -- Sessions could reference another project's type. Give the project its own type, restricted to its
        -- own default agent group, without copying the other project's name or settings.
        INSERT INTO session_types (id, project_id, name, agent_group_ids)
        SELECT DISTINCT session_type_id, project_id, session_type_id, '["default"]'::jsonb FROM sessions
        ON CONFLICT DO NOTHING;

        ALTER TABLE sessions ADD FOREIGN KEY (project_id, session_type_id)
            REFERENCES session_types(project_id, id) ON DELETE CASCADE;
    END IF;
END $$;

-- ===============================================
-- INDEXES FOR PERFORMANCE
-- ===============================================

-- User indexes (fixed to use user_id instead of id)
CREATE INDEX IF NOT EXISTS idx_users_user_id ON users(user_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_users_created_at ON users(created_at) WHERE deleted_at IS NULL;

-- Session indexes (removed ended_at references)
CREATE INDEX IF NOT EXISTS idx_sessions_session_id ON sessions(session_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_sessions_session_type ON sessions(session_type_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_sessions_created_at ON sessions(created_at) WHERE deleted_at IS NULL;

-- Message indexes (updated without space_id)
CREATE INDEX IF NOT EXISTS idx_messages_session_agent ON messages(session_id, agent_id) WHERE deleted_at IS NULL;
-- Supports the message quota count, which runs before every write.
CREATE INDEX IF NOT EXISTS idx_messages_project_active ON messages(project_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_messages_agent_id ON messages(agent_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_messages_created_at ON messages(created_at) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_messages_embedding ON messages USING ivfflat (embedding vector_cosine_ops) WITH (lists = 100) WHERE deleted_at IS NULL AND embedding IS NOT NULL;

-- Fact indexes (updated without space_id)
CREATE INDEX IF NOT EXISTS idx_facts_agent_id ON facts(agent_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_facts_rating ON facts(rating DESC) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_facts_created_at ON facts(created_at) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_facts_embedding ON facts USING ivfflat (embedding vector_cosine_ops) WITH (lists = 100) WHERE deleted_at IS NULL AND embedding IS NOT NULL;

-- Embedding indexes (updated without space_id)
CREATE INDEX IF NOT EXISTS idx_message_embeddings_agent_id ON message_embeddings(agent_id) WHERE deleted_at IS NULL AND is_deleted = false;
CREATE INDEX IF NOT EXISTS idx_message_embeddings_embedding ON message_embeddings USING ivfflat (embedding vector_cosine_ops) WITH (lists = 100) WHERE deleted_at IS NULL AND is_deleted = false;
CREATE INDEX IF NOT EXISTS idx_fact_embeddings_agent_id ON fact_embeddings(agent_id) WHERE deleted_at IS NULL AND is_deleted = false;
CREATE INDEX IF NOT EXISTS idx_fact_embeddings_embedding ON fact_embeddings USING ivfflat (embedding vector_cosine_ops) WITH (lists = 100) WHERE deleted_at IS NULL AND is_deleted = false;

-- Orchestrator indexes (removed agent_group_ids from agents)
CREATE INDEX IF NOT EXISTS idx_agent_groups_agent_ids ON agent_groups USING GIN (agent_ids);
CREATE INDEX IF NOT EXISTS idx_agent_groups_created_at ON agent_groups(created_at);

-- Agent indexes (removed agent_group_ids reference)
CREATE INDEX IF NOT EXISTS idx_agents_permission ON agents(permission);
CREATE INDEX IF NOT EXISTS idx_agents_status ON agents(status);
CREATE INDEX IF NOT EXISTS idx_agents_created_at ON agents(created_at);

CREATE INDEX IF NOT EXISTS idx_session_types_agent_group_ids ON session_types USING GIN (agent_group_ids);
CREATE INDEX IF NOT EXISTS idx_session_types_created_at ON session_types(created_at);

CREATE INDEX IF NOT EXISTS idx_agent_interaction_logs_agent_id ON agent_interaction_logs(agent_id);
CREATE INDEX IF NOT EXISTS idx_agent_interaction_logs_user_id ON agent_interaction_logs(user_id);
CREATE INDEX IF NOT EXISTS idx_agent_interaction_logs_session_id ON agent_interaction_logs(session_id);
CREATE INDEX IF NOT EXISTS idx_agent_interaction_logs_timestamp ON agent_interaction_logs(timestamp);

-- ===============================================
-- UPDATE TRIGGERS
-- ===============================================

CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = CURRENT_TIMESTAMP;
    RETURN NEW;
END;
$$ language 'plpgsql';

-- Orchestrator triggers
DROP TRIGGER IF EXISTS update_users_updated_at ON users;
CREATE TRIGGER update_users_updated_at 
    BEFORE UPDATE ON users 
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_sessions_updated_at ON sessions;
CREATE TRIGGER update_sessions_updated_at 
    BEFORE UPDATE ON sessions 
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_agent_groups_updated_at ON agent_groups;
CREATE TRIGGER update_agent_groups_updated_at 
    BEFORE UPDATE ON agent_groups 
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_agents_updated_at ON agents;
CREATE TRIGGER update_agents_updated_at 
    BEFORE UPDATE ON agents 
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_session_types_updated_at ON session_types;
CREATE TRIGGER update_session_types_updated_at 
    BEFORE UPDATE ON session_types 
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Memory service triggers
DROP TRIGGER IF EXISTS update_messages_updated_at ON messages;
CREATE TRIGGER update_messages_updated_at 
    BEFORE UPDATE ON messages 
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_facts_updated_at ON facts;
CREATE TRIGGER update_facts_updated_at 
    BEFORE UPDATE ON facts 
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_message_embeddings_updated_at ON message_embeddings;
CREATE TRIGGER update_message_embeddings_updated_at 
    BEFORE UPDATE ON message_embeddings 
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_fact_embeddings_updated_at ON fact_embeddings;
CREATE TRIGGER update_fact_embeddings_updated_at 
    BEFORE UPDATE ON fact_embeddings 
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- ===============================================
-- DEFAULT DATA (as specified in SDK.md)
-- ===============================================

-- Give every project a default agent group and a session type that uses it
INSERT INTO agent_groups (id, project_id, name, agent_ids, description)
SELECT 'default', id, 'Default Agent Group', '[]'::jsonb, 'Default agent group for system initialization' FROM projects
ON CONFLICT DO NOTHING;

INSERT INTO session_types (id, project_id, name, agent_group_ids, description, encryption)
SELECT 'default', id, 'Default Session Type', '["default"]'::jsonb, 'Default session type for system initialization', 'SHA256' FROM projects
ON CONFLICT DO NOTHING;

-- ===============================================
-- COMPLETION MESSAGE
-- ===============================================

DO $$
BEGIN
    RAISE NOTICE 'Aionis database setup completed successfully!';
END $$; 