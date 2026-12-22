package imagestore

func SetCleanupHook(s *Store, beforeDelete, afterDelete func(key string)) {
	s.beforeRowDelete, s.afterRowDelete = beforeDelete, afterDelete
}
