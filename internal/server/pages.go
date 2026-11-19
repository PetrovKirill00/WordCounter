package server

import (
	"context"
	"errors"
	"log"
	"strings"

	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
	"github.com/PetrovKirill00/WordCounter/internal/storage"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (s *Server) AcquireURL(
	ctx context.Context,
	req *pb.AcquireURLRequest,
) (*pb.AcquireURLResponse, error) {

	if req == nil {
		return nil, status.Error(
			codes.InvalidArgument,
			"request is empty",
		)
	}
	if strings.TrimSpace(req.GetCrawlerId()) == "" {
		return nil, status.Error(
			codes.InvalidArgument,
			"crawler_id is empty",
		)
	}
	if strings.TrimSpace(req.GetUrl()) == "" {
		return nil, status.Error(
			codes.InvalidArgument,
			"url is empty",
		)
	}

	// Обращаемся к хранилищу для резервирования URL
	result, err := s.store.AcquireURL(
		ctx,
		req.GetUrl(),
		req.GetCrawlerId(),
		s.leaseSeconds,
	)

	if err != nil {
		log.Printf("acquire URL: %v", err)
		return nil, status.Error(
			codes.Internal,
			"failed to acquire URL",
		)
	}

	// Преобразуем результат хранилища в protobuf-ответ
	switch result.Status {

	case storage.AcquireStatusAcquired:
		return &pb.AcquireURLResponse{
			Status:    pb.AcquireURLStatus_ACQUIRE_URL_STATUS_ACQUIRED,
			LeaseId:   result.LeaseID,
			ExpiresAt: timestamppb.New(result.ExpiresAt),
		}, nil

	case storage.AcquireStatusBusy:
		return &pb.AcquireURLResponse{
			Status: pb.AcquireURLStatus_ACQUIRE_URL_STATUS_BUSY,
		}, nil

	case storage.AcquireStatusCompleted:
		return &pb.AcquireURLResponse{
			Status: pb.AcquireURLStatus_ACQUIRE_URL_STATUS_COMPLETED,
		}, nil

	default:
		return nil, status.Error(
			codes.Internal,
			"unknown acquire status",
		)
	}
}

func (s *Server) RenewLease(
	ctx context.Context,
	req *pb.RenewLeaseRequest,
) (*pb.RenewLeaseResponse, error) {
	if req == nil {
		return nil, status.Error(
			codes.InvalidArgument,
			"request is empty",
		)
	}
	if strings.TrimSpace(req.GetCrawlerId()) == "" {
		return nil, status.Error(
			codes.InvalidArgument,
			"crawler_id is empty",
		)
	}
	if strings.TrimSpace(req.GetUrl()) == "" {
		return nil, status.Error(
			codes.InvalidArgument,
			"url is empty",
		)
	}
	if strings.TrimSpace(req.GetLeaseId()) == "" {
		return nil, status.Error(
			codes.InvalidArgument,
			"lease_id is empty",
		)
	}

	// Просим хранилище продлить аренду
	expiresAt, err := s.store.RenewLease(
		ctx,
		req.GetUrl(),
		req.GetCrawlerId(),
		req.GetLeaseId(),
		s.leaseSeconds,
	)

	// Аренда не найдена среди действующих или больше не принадлежит crawler'у
	if errors.Is(err, storage.ErrLeaseNotRenewable) {
		return nil, status.Error(
			codes.FailedPrecondition,
			"lease is not active",
		)
	}

	// Ошибка выполнения операции с PostgreSQL
	if err != nil {
		log.Printf("renew lease: %v", err)
		return nil, status.Error(
			codes.Internal,
			"failed to renew lease",
		)
	}

	// Продление прошло успешно
	// Преобразуем time.Time в protobuf Timestamp
	return &pb.RenewLeaseResponse{
		ExpiresAt: timestamppb.New(expiresAt),
	}, nil
}

func (s *Server) SubmitResult(
	ctx context.Context,
	req *pb.SubmitResultRequest,
) (*pb.SubmitResultResponse, error) {
	// Проверяем запрос и его обязательные поля
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "req is nil")
	}
	if (strings.TrimSpace(req.GetCrawlerId()) == "") {
		return nil, status.Error(codes.InvalidArgument, "crawler_id is empty")
	}
	if (strings.TrimSpace(req.GetUrl()) == "") {
		return nil, status.Error(codes.InvalidArgument, "url is empty")
	}
	if (strings.TrimSpace(req.GetLeaseId()) == "") {
		return nil, status.Error(codes.InvalidArgument, "lease_id is empty")
	}

	// Передаём данные в хранилище
	err := s.store.SubmitResult(
		ctx,
		req.GetUrl(),
		req.GetCrawlerId(),
		req.GetLeaseId(),
		req.GetWordCounts(),
	)

	// Crawler передал неположительное количество слов
	if errors.Is(err, storage.ErrInvalidWordCounts) {
		return nil, status.Error(
			codes.InvalidArgument,
			err.Error(),
		)
	}

	// Аренда недействительна или страница уже обработана
	if errors.Is(err, storage.ErrSubmitLeaseNotActive) {
		return nil, status.Error(
			codes.FailedPrecondition,
			"lease is not active or page is already completed",
		)
	}

	// Ошибка при сохранении результатов в PostgreSQL
	if err != nil {
		log.Printf("submit result: %v", err)
		return nil, status.Error(
			codes.Internal,
			"failed to submit result",
		)
	}

	// Транзакция успешно завершена
	return &pb.SubmitResultResponse{}, nil
}