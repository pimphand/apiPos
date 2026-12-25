import http from '@/lib/http';

export interface ContainerLogsResponse {
  container: string;
  since: string;
  logs: string;
  truncated: boolean;
}

export const systemLogsService = {
  async get(): Promise<ContainerLogsResponse> {
    const response = await http.get<ContainerLogsResponse>('/v1/system/logs');
    return response.data;
  },
};
