import { check } from 'k6';
import http from 'k6/http';

import { URL } from '../libs/jslib.k6.js';

export function exchangeToken(urlPrefix, refreshToken = "") {
  const url = `${urlPrefix}/refresh-token`;
  const urlObj = new URL(url);
  const params = {
    headers: {
      'Content-Type': 'application/json;utf-8',
      'Cache-Control': 'no-cache',
      'Host': urlObj.host,
      'Origin': urlObj.origin,
      'Referer': urlObj.origin + '/apps',
      'Pragma': 'no-cache',
      'Priority': 'u=1, i',
      'Accept': '*/*',
      'Sec-Fetch-Dest': 'empty',
      'Sec-Fetch-Mode': 'cors',
      'Sec-Fetch-Site': 'same-origin',
      'User-Agent': 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36',
    }
  };

  const body = {
    refresh_token: refreshToken,
  };

  var response;
  try {
    response = http.post(
      url,
      JSON.stringify(body),
      params
    );
  } catch (error) {
    throw new Error(`Failed to exchange token: ${error.message}`);
  }

  const responseBody = response.json();

  const ok = check(response, {
    'refresh login is status 200': (r) => r.status === 200,
    'refresh login has access token': (r) => responseBody.data && responseBody.data.access_token,
    'refresh login has refresh token': (r) => responseBody.data && responseBody.data.refresh_token,
  });

  if (ok) {
    return {
      accessToken: responseBody.data.access_token,
      refreshToken: responseBody.data.refresh_token,
    };
  } else {
    throw new Error(`Failed to refresh token: ${response.status} - ${response.status_text}`);
  }
}