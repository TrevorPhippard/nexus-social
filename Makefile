.PHONY: proto sqlc test-go test-ui up down

proto:
	mkdir -p proto/gen/auth/v1 proto/gen/profile/v1 proto/gen/social/v1 proto/gen/feed/v1
	protoc -I proto \
		--go_out=proto --go_opt=module=github.com/nexus-social/proto \
		--go-grpc_out=proto --go-grpc_opt=module=github.com/nexus-social/proto \
		proto/*.proto

sqlc:
	for svc in auth-service profile-service social-service feed-service; do \
		(cd services/$$svc && sqlc generate); \
	done

test-go:
	(cd services/auth-service && go test -v ./...)
	(cd services/feed-service && go test -v ./...)
	(cd outbox-relay && go test -v ./...)

test-ui:
	(cd frontend && npm test)

up:
	chmod +x run.sh && ./run.sh

down:
	docker compose down --remove-orphans
