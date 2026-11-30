package chartreport

import (
	"context"

	"savicar-api/internal/domain/chartreport"
)

type Service struct {
	repo chartreport.Repository
}

func NewService(repo chartreport.Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) OrdersByMake(ctx context.Context, dateFrom, dateTo string) ([]chartreport.MakeCount, error) {
	return s.repo.OrdersByMake(ctx, dateFrom, dateTo)
}

func (s *Service) OrdersByCar(ctx context.Context, idModel int, dateFrom, dateTo string) ([]chartreport.CarCount, error) {
	return s.repo.OrdersByCar(ctx, idModel, dateFrom, dateTo)
}

func (s *Service) OrdersOfCar(ctx context.Context, idCustomerModel int, dateFrom, dateTo string) ([]chartreport.OrderBrief, error) {
	return s.repo.OrdersOfCar(ctx, idCustomerModel, dateFrom, dateTo)
}

func (s *Service) OrdersByPeriod(ctx context.Context, byMonth bool, dateFrom, dateTo string) ([]chartreport.PeriodCount, error) {
	return s.repo.OrdersByPeriod(ctx, byMonth, dateFrom, dateTo)
}

func (s *Service) OrdersByModel(ctx context.Context, idMake int, dateFrom, dateTo string) ([]chartreport.ModelCount, error) {
	return s.repo.OrdersByModel(ctx, idMake, dateFrom, dateTo)
}
