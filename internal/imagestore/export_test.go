package imagestore

import "os"

func SetCleanupHook(s *Store, beforeDelete, afterDelete func(key string)) {
	s.beforeRowDelete, s.afterRowDelete = beforeDelete, afterDelete
}

func SetProbeStat(f func(name string) (os.FileInfo, error)) (restore func()) {
	old := probeStat
	probeStat = f
	return func() { probeStat = old }
}
