package material

const (
	MaxFileUniqueID = 64
	MaxImageKey     = 70
)

func ValidFileUniqueID(s string) bool { return validKey(s, MaxFileUniqueID) }

func ValidImageKey(s string) bool { return validKey(s, MaxImageKey) }

func ImageKey(fileUniqueID, kind string) (string, bool) {
	if !ValidFileUniqueID(fileUniqueID) {
		return "", false
	}
	switch kind {
	case KindGIFFirst:
		return fileUniqueID + "-first", true
	case KindGIFLast:
		return fileUniqueID + "-last", true
	}
	return fileUniqueID, true
}

func validKey(s string, limit int) bool {
	if s == "" || len(s) > limit {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}
