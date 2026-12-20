import { useQuery } from '@tanstack/react-query';
import { LogOut } from 'lucide-react';

import { Button } from '@/components/ui/button';
import { useAuth } from '@/lib/auth/context';

// Who is logged in, and the way out.
export function Account() {
  const { api, session } = useAuth();
  const me = useQuery({
    queryKey: ['me'],
    queryFn: async () => {
      const { data, response } = await api.GET('/auth/me');
      return { user: data, status: response.status };
    },
  });
  return (
    <div className="text-sm">
      {me.data?.user && (
        <p className="hidden md:block">
          <span className="block truncate">{me.data.user.email}</span>
          <span className="text-muted-foreground">{me.data.user.role}</span>
        </p>
      )}
      {me.data?.status === 403 && <p role="alert">Your account is not active.</p>}
      <Button variant="ghost" size="icon" aria-label="Log out" onClick={() => session.logout()}>
        <LogOut aria-hidden />
      </Button>
    </div>
  );
}
