package store

import "database/sql"

func (s *Store) Reader() *sql.DB { return s.read }
