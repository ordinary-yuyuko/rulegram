package imagestore

func SetCleanupHook(s *Store, beforeDelete, afterDelete func(hash string)) {
	s.beforeRowDelete, s.afterRowDelete = beforeDelete, afterDelete
}
