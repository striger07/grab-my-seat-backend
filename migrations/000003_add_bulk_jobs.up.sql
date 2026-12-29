CREATE TABLE IF NOT EXISTS bulk_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    job_type varchar(50) NOT NULL DEFAULT 'THEATER_IMPORT',
    admin_email varchar(255) NOT NULL,
    status varchar(30) NOT NULL DEFAULT 'PENDING', -- PENDING, PROCESSING, COMPLETED, COMPLETED_WITH_ERRORS, FAILED
    total_rows int NOT NULL DEFAULT 0,
    success_count int NOT NULL DEFAULT 0,
    failed_count int NOT NULL DEFAULT 0,
    payload jsonb NOT NULL DEFAULT '[]'::jsonb,
    error_report jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_at timestamptz NOT NULL DEFAULT NOW(),
    completed_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_bulk_jobs_status ON bulk_jobs(status);
ALTER TABLE bulk_jobs ADD COLUMN IF NOT EXISTS file_path TEXT;