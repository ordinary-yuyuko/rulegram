package blueprint

import "context"

func (s *Service) CheckGraph(ctx context.Context, groupID int64, g Graph) (Validation, error) {
	return ValidateGraph(ctx, g, groupID, s.checker())
}
