import createClient from 'openapi-fetch';
import type { paths } from './schema';

export const apiClient = createClient<paths>({ baseUrl: '' });

export type Schema = paths;

