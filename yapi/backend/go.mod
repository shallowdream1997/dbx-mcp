module yapi/backend

go 1.22

require (
	github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk v0.1.0
	github.com/yuin/goldmark v1.7.16
)

replace github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk => ../../zentao/backend/sdk/dbxpluginsdk
