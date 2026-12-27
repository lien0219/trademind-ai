import { useId, useState } from 'react';
import {
  ApiOutlined,
  CodeOutlined,
  ControlOutlined,
  CopyOutlined,
  DownloadOutlined,
  FileTextOutlined,
  KeyOutlined,
  QuestionCircleOutlined,
} from '@ant-design/icons';
import { Alert, Button, Popover, Radio, Select, Tag, Typography, message } from 'antd';
import { tr } from '@/i18n';
import { diagnoseMcp, type McpOverview } from '@/services/mcp';
import { captureTenantContext, isTenantContextCurrent } from '@/utils/tenantContext';
import { connectionTemplate, downloadTemplate, type Target } from './templates';
import { toolName, statusName } from './labels';
import './Guide.less';

const filenames: Record<Target, string> = {
  Codex: 'config.toml',
  'Claude Code': '.mcp.json',
  Cursor: '.cursor/mcp.json',
  JSON: '.mcp.json',
};

function TemplatePreview({ target, endpoint, local }: { target: Target; endpoint: string; local: boolean }) {
  const template = connectionTemplate(target, endpoint, local);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(template);
      message.success(tr('已复制'));
    } catch {
      message.warning(tr('复制失败，请手动复制'));
    }
  };
  return (
    <section className="tm-mcp-guide__editor" aria-label={tr('配置模板')}>
      <div className="tm-mcp-guide__toolbar">
        <h3>
          <FileTextOutlined />
          {filenames[target]}
        </h3>
        <div className="tm-mcp-guide__actions">
          <Button
            size="small"
            icon={<DownloadOutlined />}
            onClick={() => downloadTemplate(template, target === 'Codex')}
          >
            {tr('下载配置')}
          </Button>
          <Button size="small" type="primary" icon={<CopyOutlined />} onClick={() => void copy()}>
            {tr('复制配置')}
          </Button>
        </div>
      </div>
      <pre className="tm-mcp-guide__code" dir="ltr">
        <code>
          {template.split('\n').map((line, index) => (
            <span key={index} className="tm-mcp-guide__line">
              {line}
            </span>
          ))}
        </code>
      </pre>
    </section>
  );
}

export function Guide({ data, endpoint }: { data: McpOverview; endpoint: string }) {
  const [target, setTarget] = useState<Target>('Codex');
  const [local, setLocal] = useState(false);
  const [id, setID] = useState<string>();
  const [checking, setChecking] = useState(false);
  const [result, setResult] = useState<Awaited<ReturnType<typeof diagnoseMcp>> | null>();
  const clients = data.clients.filter((c) => c.mine && !c.revokedAt);
  const client = clients.find((c) => c.id === id);
  const fieldId = useId();
  const check = async () => {
    const ctx = captureTenantContext();
    setChecking(true);
    setResult(undefined);
    try {
      const res = await diagnoseMcp(id);
      if (isTenantContextCurrent(ctx)) setResult(res);
    } catch {
      if (isTenantContextCurrent(ctx)) setResult(null);
    } finally {
      setChecking(false);
    }
  };
  return (
    <div className="tm-mcp-guide">
      <div className="tm-mcp-guide__layout">
        <section className="tm-mcp-guide__settings" aria-labelledby={`${fieldId}-heading`}>
          <h3 id={`${fieldId}-heading`}>
            <ControlOutlined />
            {tr('连接设置')}
          </h3>
          <div className="tm-mcp-guide__controls">
            <div className="tm-mcp-guide__field">
              <label htmlFor={`${fieldId}-target`}>{tr('AI 工具')}</label>
              <Select<Target>
                id={`${fieldId}-target`}
                value={target}
                onChange={setTarget}
                options={Object.keys(filenames).map((value) => ({ value, label: value }))}
              />
            </div>
            <div className="tm-mcp-guide__field">
              <span id={`${fieldId}-transport`}>{tr('连接方式')}</span>
              <Radio.Group
                aria-labelledby={`${fieldId}-transport`}
                name={`${fieldId}-protocol`}
                value={client?.redirect ? false : local}
                onChange={(e) => setLocal(e.target.value)}
              >
                <Radio.Button value={false}>HTTP</Radio.Button>
                <Radio.Button value={true} disabled={!!client?.redirect}>
                  stdio
                </Radio.Button>
              </Radio.Group>
            </div>
            <div className="tm-mcp-guide__field">
              <label htmlFor={`${fieldId}-client`}>{tr('客户端授权')}</label>
              <Select<string>
                allowClear
                id={`${fieldId}-client`}
                placeholder={tr('选择授权（可选）')}
                disabled={checking}
                value={client?.id}
                onChange={(value) => {
                  setID(value);
                  setResult(undefined);
                }}
                options={clients.map((c) => ({ value: c.id, label: c.name }))}
              />
            </div>
            <div className="tm-mcp-guide__actions">
              <Button loading={checking} icon={<ApiOutlined />} onClick={() => void check()}>
                {tr('检测服务')}
              </Button>
              <Popover
                trigger="click"
                placement="bottom"
                content={
                  <div className="tm-mcp-guide__errors">
                    <span>401 · {tr('需重新授权')}</span>
                    <span>403 · {tr('无权限')}</span>
                    <span>429 · {tr('已限流')}</span>
                  </div>
                }
              >
                <Button type="link" icon={<QuestionCircleOutlined />}>
                  {tr('常见错误')}
                </Button>
              </Popover>
            </div>
          </div>
          {client && (
            <div className="tm-mcp-guide__grant">
              <Tag color={client.state === 'active' ? 'success' : 'default'}>{statusName(client.state)}</Tag>
              {client.tools.map(toolName).join(' / ')}
            </div>
          )}
          {result !== undefined && (
            <div role="status">
              <Alert
                showIcon
                type={result === null ? 'error' : result.enabled ? 'success' : 'warning'}
                message={result === null ? tr('检测失败') : result.enabled ? tr('服务可用') : tr('未启用')}
                description={
                  result?.enabled
                    ? `${result.version} · ${tr('工具')} ${result.tools.length} · ${tr('任务')} ${result.jobs ? tr('已启用') : tr('未启用')}`
                    : undefined
                }
              />
            </div>
          )}
        </section>
        <div className="tm-mcp-guide__output">
          {client?.redirect ? (
            <section className="tm-mcp-guide__oauth">
              <h3>
                <KeyOutlined />
                OAuth · PKCE S256
              </h3>
              <div className="tm-mcp-guide__field">
                <Typography.Text type="secondary">{tr('授权 ID')}</Typography.Text>
                <Typography.Text copyable>{client.id}</Typography.Text>
              </div>
              <div className="tm-mcp-guide__field">
                <Typography.Text type="secondary">{tr('回调地址')}</Typography.Text>
                <Typography.Text copyable>{client.redirect}</Typography.Text>
              </div>
              <Typography.Text type="secondary">
                {tr('使用 OAuth 时，请登记固定回调地址，在客户端填写授权 ID，并使用 PKCE S256。')}
              </Typography.Text>
            </section>
          ) : (
            <TemplatePreview target={target} endpoint={endpoint} local={local} />
          )}
          <div className="tm-mcp-guide__notes">
            {!client?.redirect && (
              <section>
                <h3>
                  <KeyOutlined />
                  {tr('环境变量')}
                </h3>
                <Typography.Text className="tm-mcp-guide__variable" copyable>
                  TRADEMIND_MCP_TOKEN
                </Typography.Text>
                <Typography.Text type="secondary">
                  {tr('将独立令牌保存为客户端环境变量，配置模板不包含密钥。')}
                </Typography.Text>
                {local && (
                  <Typography.Text type="secondary">
                    {tr('请先构建本地桥接程序，并将命令替换为程序绝对路径。')}
                  </Typography.Text>
                )}
              </section>
            )}
            <section>
              <h3>
                <CodeOutlined />
                {tr('测试指令')}
              </h3>
              <Typography.Text copyable>{tr('查询前五条商品草稿，仅返回标题和状态。')}</Typography.Text>
              <Typography.Text type="secondary">
                {tr('连接后刷新工具列表。草稿和任务请在操作确认中核对，提交不代表完成。')}
              </Typography.Text>
            </section>
          </div>
        </div>
      </div>
    </div>
  );
}
