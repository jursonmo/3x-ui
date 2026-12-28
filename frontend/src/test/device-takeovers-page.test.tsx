import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';
import DeviceTakeoversPage from '@/pages/clients/DeviceTakeoversPage';
import { ThemeProvider } from '@/hooks/useTheme';
import { HttpUtil } from '@/utils';

vi.mock('@/layouts/AppSidebar', () => ({ default: () => null }));

it('shows both devices separately when a takeover used the same source IP', async () => {
  vi.spyOn(HttpUtil, 'get').mockResolvedValue({
    success: true,
    msg: '',
    obj: [
      {
        id: 7,
        createdAt: 1700000000000,
        email: 'acct@example.test',
        oldDevice: 'phone123',
        newDevice: 'laptop456',
        oldIp: '192.0.2.1',
        newIp: '192.0.2.1',
        closed: 3,
      },
    ],
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ThemeProvider>
        <DeviceTakeoversPage />
      </ThemeProvider>
    </QueryClientProvider>,
  );
  expect(await screen.findByText('acct@example.test')).toBeTruthy();
  expect(screen.getByText('phone123 · 192.0.2.1')).toBeTruthy();
  expect(screen.getByText('laptop456 · 192.0.2.1')).toBeTruthy();
  expect(screen.getByText('3')).toBeTruthy();
});
