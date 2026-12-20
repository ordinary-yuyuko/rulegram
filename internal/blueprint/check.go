package blueprint

import "context"

func (s *Service) CheckGraph(ctx context.Context, groupID int64, g Graph) (Validation, error) {
	gs, err := s.grantsFor(ctx, groupID)
	if err != nil {
		return Validation{}, err
	}
	return ValidateGraph(ctx, g, groupID, s.checker(), gs)
}
