ALTER TABLE companies DROP CONSTRAINT companies_ats_type_check;
ALTER TABLE companies ADD CONSTRAINT companies_ats_type_check CHECK (ats_type IN ('greenhouse', 'lever', 'ashby', 'workday', 'workable', 'smartrecruiters', 'teamtailor', 'recruitee', 'personio', 'icims', 'successfactors', 'oracle', 'generic', 'eightfold', 'oleeo', 'phenom', 'avature', 'apple', 'amazon'));
