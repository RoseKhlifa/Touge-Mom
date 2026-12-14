import { BrowserApi, type EducoderApi } from '../../web/src/api';

/**
 * The service's API: the client's own service in the window, the same calls
 * the website makes. During development ?mock picks sample data instead.
 */
export let api: EducoderApi = new BrowserApi('');

export function useSampleApi(sample: EducoderApi): void {
  api = sample;
}

export const links = {
  repo: 'https://github.com/RoseKhlifa/Touge-Mom',
  issues: 'https://github.com/RoseKhlifa/Touge-Mom/issues',
  releases: 'https://github.com/RoseKhlifa/Touge-Mom/releases',
  educoder: 'https://www.educoder.net',
  deepseek: 'https://platform.deepseek.com',
};
