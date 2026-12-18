package auth

func (s *Service) IsRoot(telegramID int64) bool {
	_, ok := s.rootIDs[telegramID]
	return ok
}
