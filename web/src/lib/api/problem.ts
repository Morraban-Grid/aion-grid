// What the screens say when the API does not give what was asked.
export class ApiError extends Error {
  status: number;
  constructor(status: number, problem?: unknown) {
    super(explain(status, problem));
    this.status = status;
  }
}

function explain(status: number, problem: unknown): string {
  if (status === 429) return 'Too many requests. Wait a moment and try again.';
  if (status >= 500) return 'Aion cannot be reached. Try again.';
  const { detail, title, errors } = (problem ?? {}) as {
    detail?: string;
    title?: string;
    errors?: { field: string; message: string }[];
  };
  const fields = errors?.map((error) => `${error.field}: ${error.message}`) ?? [];
  return [detail ?? title ?? 'The request was refused.', ...fields].join(' ');
}

interface Answer<T> {
  data?: T;
  error?: unknown;
  response: Response;
}

// The data of an answer of the client, or an ApiError.
export async function read<T>(request: Promise<Answer<T>>): Promise<T> {
  let answer: Answer<T>;
  try {
    answer = await request;
  } catch {
    throw new ApiError(503);
  }
  if (answer.data === undefined) throw new ApiError(answer.response.status, answer.error);
  return answer.data;
}
