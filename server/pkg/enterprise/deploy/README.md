# AppRunner Compose prerequisites

Enterprise does not create an Environment or start an AppRunner automatically.
After the server starts, create a shared external Environment in the dashboard
and download its Compose bundle. The bundle contains that Environment's runner
configuration and join token.

The generated AppRunner must be able to reach the Enterprise control endpoint,
sandbox, and plugin daemon on the shared Dify Docker network. Set
`DIFY_DOCKER_NETWORK` to that existing external network before starting the
server or the generated bundle.
