package server

import (
	pb "github.com/PetrovKirill00/WordCounter/gen/go/wordcount/v1"
	"github.com/PetrovKirill00/WordCounter/internal/storage"
)

// Server реализует gRPC-сервис WordCountService
type Server struct {
	pb.UnimplementedWordCountServiceServer

	store        *storage.PostgresStorage
	leaseSeconds int32
}

// Проверка реализации интерфейса на этапе компиляции
var _ pb.WordCountServiceServer = (*Server)(nil)

func New(
	store *storage.PostgresStorage,
	leaseSeconds int32,
) *Server {
	return &Server{
		store:        store,
		leaseSeconds: leaseSeconds,
	}
}
