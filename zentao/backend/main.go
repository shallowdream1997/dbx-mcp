package main

import (
	"log"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"

	"zentao/backend/internal/app"
)

func main() {
	server := dbxpluginsdk.NewServer(dbxpluginsdk.Metadata{
		ID:           "com.ux168.zentao",
		Version:      version,
		Capabilities: []string{"connections", "mcp"},
	}, app.New())
	if err := server.Serve(); err != nil {
		log.Fatal(err)
	}
}

var version = "0.14.10"
