// Package api holds the server interfaces and models generated from docs/api.
package api

//go:generate go run ../../tools/oapigen -spec ../../docs/api/bancho/openapi.yaml -package banchoapi -out bancho/server.gen.go
//go:generate go run ../../tools/oapigen -spec ../../docs/api/osu/openapi.yaml -package osuapi -out osu/server.gen.go
//go:generate go run ../../tools/oapigen -spec ../../docs/api/beatmaps/openapi.yaml -package beatmapsapi -out beatmaps/server.gen.go
//go:generate go run ../../tools/oapigen -spec ../../docs/api/avatars/openapi.yaml -package avatarsapi -out avatars/server.gen.go
//go:generate go run ../../tools/oapigen -spec ../../docs/api/assets/openapi.yaml -package assetsapi -out assets/server.gen.go
//go:generate go run ../../tools/oapigen -spec ../../docs/api/web/openapi.yaml -package webapi -out web/server.gen.go
