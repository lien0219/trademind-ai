export type Target = 'Codex' | 'Claude Code' | 'Cursor' | 'JSON';
// Secrets are supplied by the client, never interpolated into downloads.
export function connectionTemplate(client: Target, endpoint: string, local: boolean) {
  const name = 'TRADEMIND_MCP_TOKEN';
  if (client === 'Codex') {
    const config = local
      ? [
          'command = "mcp-stdio"',
          `env_vars = ["${name}"]`,
          '[mcp_servers.trademind.env]',
          `TRADEMIND_MCP_URL = ${JSON.stringify(endpoint)}`,
        ]
      : [`url = ${JSON.stringify(endpoint)}`, `bearer_token_env_var = "${name}"`];
    return ['[mcp_servers.trademind]', ...config].join('\n');
  }
  const token = client === 'Cursor' ? '${env:TRADEMIND_MCP_TOKEN}' : '${TRADEMIND_MCP_TOKEN}';
  const server = local
    ? { command: 'mcp-stdio', env: { TRADEMIND_MCP_URL: endpoint, TRADEMIND_MCP_TOKEN: token } }
    : {
        ...(client === 'Claude Code' ? { type: 'http' } : {}),
        url: endpoint,
        headers: { Authorization: `Bearer ${token}` },
      };
  return JSON.stringify({ mcpServers: { trademind: server } }, null, 2);
}
export function downloadTemplate(text: string, toml: boolean) {
  const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }));
  const a = document.createElement('a');
  a.href = url;
  a.download = `trademind-mcp.${toml ? 'toml' : 'json'}`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
