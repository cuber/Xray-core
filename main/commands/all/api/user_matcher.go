package api

import (
	"github.com/xtls/xray-core/app/router/command"
	"github.com/xtls/xray-core/main/commands/base"
)

var cmdUserMatcher = &base.Command{
	CustomFlags: true,
	UsageLine:   "{{.Exec}} api usermatcher [--server=127.0.0.1:8080]",
	Short:       "Read the runtime user-matcher grammar, limits and revocation capability",
	Long: `Read runtime user-matcher capability from RoutingService. Missing or unavailable
fields never imply support. Consumer activation additionally requires HandlerService
closing-state availability and a matching Core instance ID. This command changes no state.`,
	Run: func(cmd *base.Command, args []string) {
		setSharedFlags(cmd)
		cmd.Flag.Parse(args)
		conn, ctx, close := dialAPIServer()
		defer close()
		response, err := command.NewRoutingServiceClient(conn).GetUserMatcherInfo(ctx, &command.GetUserMatcherInfoRequest{})
		if err != nil {
			base.Fatalf("user matcher unavailable: %s", err)
		}
		showJSONResponse(response)
	},
}
