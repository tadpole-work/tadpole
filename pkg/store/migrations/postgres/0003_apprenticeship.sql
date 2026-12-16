ALTER TABLE jobs DROP CONSTRAINT jobs_role_type_check;
ALTER TABLE jobs ADD CONSTRAINT jobs_role_type_check CHECK (role_type IN ('spring_week', 'insight', 'internship', 'placement', 'grad_scheme', 'apprenticeship', 'other', 'none'));
