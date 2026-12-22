package exportstore

func SetRename(t interface{ Cleanup(func()) }, f func(oldpath, newpath string) error) {
	old := rename
	rename = f
	t.Cleanup(func() { rename = old })
}
