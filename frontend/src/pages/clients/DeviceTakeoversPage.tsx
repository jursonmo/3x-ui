import { Alert, Card, ConfigProvider, Layout, Table } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { z } from 'zod';
import { DeviceTakeoverSchema } from '@/generated/zod';
import AppSidebar from '@/layouts/AppSidebar';
import { useTheme } from '@/hooks/useTheme';
import { useDatepicker } from '@/hooks/useDatepicker';
import { HttpUtil, IntlUtil } from '@/utils';

const rows = z.array(DeviceTakeoverSchema);

export default function DeviceTakeoversPage() {
  const { t } = useTranslation();
  const { isDark, isUltra, antdThemeConfig } = useTheme();
  const { datepicker } = useDatepicker();
  const history = useQuery({
    queryKey: ['clients', 'deviceTakeovers'],
    refetchInterval: 10000,
    queryFn: async () => {
      const msg = await HttpUtil.get<unknown>('/panel/api/clients/deviceTakeovers');
      if (!msg?.success) throw new Error(msg?.msg || t('fail'));
      return rows.parse(msg.obj);
    },
  });
  return (
    <ConfigProvider theme={antdThemeConfig}>
      <Layout
        className={['clients-page', isDark && 'is-dark', isUltra && 'is-ultra']
          .filter(Boolean)
          .join(' ')}
      >
        <AppSidebar />
        <Layout className="content-shell">
          <Layout.Content className="content-area" id="content-layout">
            <Card title={t('menu.deviceTakeovers')}>
              {history.error && <Alert type="error" title={history.error.message} />}
              <Table
                rowKey="id"
                dataSource={history.data}
                loading={history.isLoading}
                scroll={{ x: true }}
                columns={[
                  {
                    title: t('pages.clients.time'),
                    dataIndex: 'createdAt',
                    render: (v: number) => IntlUtil.formatDate(v, datepicker),
                  },
                  { title: t('pages.clients.email'), dataIndex: 'email' },
                  { title: t('from'), render: (_, row) => row.oldDevice + ' · ' + row.oldIp },
                  { title: t('to'), render: (_, row) => row.newDevice + ' · ' + row.newIp },
                  { title: t('pages.clients.closedStreams'), dataIndex: 'closed' },
                ]}
              />
            </Card>
          </Layout.Content>
        </Layout>
      </Layout>
    </ConfigProvider>
  );
}
