import { useQuery } from '@tanstack/react-query';

import { useAuth } from '@/lib/auth/context';

// Who is logged in.
export function useMe() {
  const { api } = useAuth();
  return useQuery({
    queryKey: ['me'],
    queryFn: async () => {
      const { data, response } = await api.GET('/auth/me');
      return { user: data, status: response.status };
    },
  });
}

// Only an administrator is offered what changes things; the API decides anyway.
export const useIsAdmin = () => useMe().data?.user?.role === 'admin';
