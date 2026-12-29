import { check } from 'k6';
import http from 'k6/http';
import { URL } from '../libs/jslib.k6.js';
import { exchangeToken } from './exchangeToken.js';

class LoggedInAccount {
  constructor(email = "", accessToken = "", refreshToken = "", consoleUrl = "") {
    this.accessToken = accessToken;
    this.refreshToken = refreshToken;
    this.email = email;
    this.consoleUrl = consoleUrl;

    this._token_expiry = Date.now();
  }

  getAccessToken() {
    const now = Date.now();
    if (this._token_expiry <= now) {
      const res = exchangeToken(this.consoleUrl, this.refreshToken);
      this.accessToken = res.accessToken;
      this.refreshToken = res.refreshToken;
      this._token_expiry = now + 180 * 1000; // 3 minutes
    }
    return this.accessToken;
  }
}

export function login(consoleUrl = "", email = "", password = "") {
  const url = `${consoleUrl}/login`;
  const urlObj = new URL(url);
  const payload = {
    email: email,
    language: 'en-US',
    password: password,
    remember_me: true
  };
  const params = {
    headers: {
      'Content-Type': 'application/json',
      'Authorization': 'Bearer',
      'Accept': '*/*',
      'Cache-Control': 'no-cache',
      'Pragma': 'no-cache',
      'Host': urlObj.host,
      'Origin': urlObj.origin,
      'Referer': urlObj.origin + '/signin',
      'Referrer-Policy': 'strict-origin-when-cross-origin',
      'User-Agent': 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/137.0.0.0 Safari/537.36',
    }
  };
  const res = http.post(url, JSON.stringify(payload), params);
  const responseBody = res.json();

  const ok = check(res, {
    'login is status 200': (r) => r.status === 200,
    'login has token': (r) => responseBody.data && responseBody.data.access_token && responseBody.data.refresh_token
  });
  if (!ok) {
    throw new Error(`Login failed: ${res.status} - ${res.status_text}`);
  }

  return new LoggedInAccount(
    email,
    responseBody.data.access_token,
    responseBody.data.refresh_token,
    consoleUrl
  );
}