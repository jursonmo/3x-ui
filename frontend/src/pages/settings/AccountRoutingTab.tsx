import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Alert, Button, Input, Modal, Popconfirm, Select, Space, Table, Typography } from 'antd';
import { HttpUtil } from '@/utils';

type Policy = { id: number; name: string; domains: string[] };
type Account = { email: string; subId: string; policyId: number };
type Data = {
  base: string;
  accounts: Account[];
  policies: Policy[];
  routing: Record<number, unknown>;
};
const endpoint = '/panel/api/setting/sub-policies';
const json = { headers: { 'Content-Type': 'application/json' } };

export default function AccountRoutingTab() {
  const [editing, setEditing] = useState<Policy | null>(null);
  const [preview, setPreview] = useState<number | null>(null);
  const [showLink, setShowLink] = useState<string | null>(null);
  const [search, setSearch] = useState('');
  const [busy, setBusy] = useState(false);
  const query = useQuery({
    queryKey: ['subscription-account-policies'],
    queryFn: async () => {
      const response = await HttpUtil.get<Data>(endpoint);
      if (!response.success || !response.obj) throw new Error(response.msg);
      return response.obj;
    },
  });
  const data = query.data;
  async function save(path: string, payload: unknown) {
    setBusy(true);
    try {
      const response = await HttpUtil.post(endpoint + path, payload, json);
      if (response.success) {
        setEditing(null);
        await query.refetch();
      }
    } finally {
      setBusy(false);
    }
  }
  return (
    <Space orientation="vertical" style={{ width: '100%' }}>
      {query.isError && <Alert type="error" title={query.error.message} />}
      <Typography.Title level={4}>路由策略</Typography.Title>
      <Button onClick={() => setEditing({ id: 0, name: '', domains: [] })}>新建策略</Button>
      <Table
        rowKey="id"
        size="small"
        dataSource={data?.policies}
        columns={[
          { title: '名称', dataIndex: 'name' },
          { title: '走代理的域名', render: (_, p) => p.domains.join('、') },
          {
            title: '操作',
            render: (_, p) => (
              <Space>
                <Button onClick={() => setEditing(p)}>编辑</Button>
                <Button onClick={() => setPreview(p.id)}>查看 routing</Button>
                <Popconfirm
                  title="删除未使用的策略？"
                  onConfirm={() => save('/remove', { id: p.id })}
                >
                  <Button danger>删除</Button>
                </Popconfirm>
              </Space>
            ),
          },
        ]}
      />
      <Typography.Title level={4}>账户订阅</Typography.Title>
      <Typography.Text>
        策略应用于该链接生成的 Xray JSON。未列出的目标由客户端直连。节点访问权限由服务端路由控制。
      </Typography.Text>
      <Input.Search
        aria-label="搜索账户"
        placeholder="搜索账户"
        value={search}
        onChange={(e) => setSearch(e.target.value)}
      />
      <Table<Account>
        rowKey="email"
        size="small"
        loading={query.isLoading}
        dataSource={data?.accounts.filter((a) =>
          a.email.toLowerCase().includes(search.toLowerCase()),
        )}
        columns={[
          { title: '账户', dataIndex: 'email' },
          {
            title: '订阅策略',
            render: (_, a) => (
              <Select
                aria-label={a.email + ' 的策略'}
                style={{ minWidth: 150 }}
                value={a.policyId}
                disabled={busy}
                options={[
                  { value: 0, label: '全局配置' },
                  ...(data?.policies ?? []).map((p) => ({ value: p.id, label: p.name })),
                ]}
                onChange={(policyId) => void save('/bind', { subId: a.subId, policyId })}
              />
            ),
          },
          {
            title: 'JSON 订阅链接',
            render: (_, a) =>
              data?.base ? (
                <Space>
                  <Typography.Text copyable={{ text: data.base + encodeURIComponent(a.subId) }}>
                    复制链接
                  </Typography.Text>
                  <Button onClick={() => setShowLink(data.base + encodeURIComponent(a.subId))}>
                    查看
                  </Button>
                </Space>
              ) : (
                '请启用 JSON 订阅'
              ),
          },
          {
            title: '规则',
            render: (_, a) =>
              a.policyId ? (
                <Button onClick={() => setPreview(a.policyId)}>查看 routing</Button>
              ) : (
                '使用全局订阅配置'
              ),
          },
        ]}
      />
      <Modal
        title="路由策略"
        open={!!editing}
        onCancel={() => setEditing(null)}
        confirmLoading={busy}
        okButtonProps={{
          disabled: !editing?.name.trim() || !editing.domains.some((d) => d.trim()),
        }}
        onOk={() =>
          editing &&
          void save('/save', {
            ...editing,
            domains: editing.domains.map((d) => d.trim()).filter(Boolean),
          })
        }
      >
        {editing && (
          <Space orientation="vertical" style={{ width: '100%' }}>
            <label htmlFor="sub-policy-name">
              策略名称
              <Input
                id="sub-policy-name"
                value={editing.name}
                onChange={(e) => setEditing({ ...editing, name: e.target.value })}
              />
            </label>
            <label htmlFor="sub-policy-domains">
              代理域名（每行一个）
              <Input.TextArea
                id="sub-policy-domains"
                rows={6}
                placeholder="domain:google.com"
                value={editing.domains.join('\n')}
                onChange={(e) => setEditing({ ...editing, domains: e.target.value.split('\n') })}
              />
            </label>
            <Typography.Text>
              domain: 匹配域名及其子域名，full:
              只匹配完整主机名。保存后，绑定此策略的账户刷新订阅即可获取新规则。
            </Typography.Text>
          </Space>
        )}
      </Modal>
      <Modal
        title="账户 JSON 订阅链接"
        open={showLink !== null}
        footer={null}
        onCancel={() => setShowLink(null)}
      >
        <Typography.Paragraph copyable>{showLink}</Typography.Paragraph>
      </Modal>
      <Modal
        title="Xray routing"
        open={preview !== null}
        footer={null}
        onCancel={() => setPreview(null)}
      >
        <pre style={{ overflow: 'auto' }}>
          {preview !== null && JSON.stringify(data?.routing[preview], null, 2)}
        </pre>
      </Modal>
    </Space>
  );
}
