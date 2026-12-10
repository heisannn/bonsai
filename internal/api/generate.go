// Package api holds the server interfaces and models generated from docs/api.
package api

//go:generate sh -c "trap 'rm -f bancho/.openapi.gen.yaml' EXIT && redocly bundle ../../docs/api/bancho/openapi.yaml -o bancho/.openapi.gen.yaml && go tool oapi-codegen -config oapi-codegen.yaml -package banchoapi -o bancho/server.gen.go bancho/.openapi.gen.yaml"
//go:generate sh -c "trap 'rm -f osu/.openapi.gen.yaml' EXIT && redocly bundle ../../docs/api/osu/openapi.yaml -o osu/.openapi.gen.yaml && go tool oapi-codegen -config oapi-codegen.yaml -package osuapi -o osu/server.gen.go osu/.openapi.gen.yaml"
//go:generate go tool oapi-codegen -config oapi-codegen.yaml -package beatmapsapi -o beatmaps/server.gen.go ../../docs/api/beatmaps/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml -package avatarsapi -o avatars/server.gen.go ../../docs/api/avatars/openapi.yaml
//go:generate go tool oapi-codegen -config oapi-codegen.yaml -package assetsapi -o assets/server.gen.go ../../docs/api/assets/openapi.yaml
//go:generate sh -c "trap 'rm -f web/.openapi.gen.yaml' EXIT && redocly bundle ../../docs/api/web/openapi.yaml -o web/.openapi.gen.yaml && go tool oapi-codegen -config oapi-codegen.yaml -package webapi -o web/server.gen.go web/.openapi.gen.yaml"
