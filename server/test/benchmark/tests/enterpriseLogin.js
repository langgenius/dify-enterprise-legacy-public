import http from 'k6/http';
import {check} from 'k6';

export function enterpriseLogin(enterpriseUrl, email, password) {
    // console.log(`[enterpriseLogin] Attempting login for: ${email}`);
    
    const loginUrl = `${enterpriseUrl}/v1/dashboard/api/login`;
    
    const params = {
        headers: {
            "content-type": "application/json",
            "Accept": "*/*",
            "Origin": enterpriseUrl,
            "Referer": `${enterpriseUrl}/`,
        },
    };

    const payload = JSON.stringify({
        email: email,
        password: password
    });

    // console.log(`[enterpriseLogin] POST ${loginUrl}`);
    const response = http.post(loginUrl, payload, params);
    
    // console.log(`[enterpriseLogin] Response status: ${response.status}`);
    // console.log(`[enterpriseLogin] Response body: ${response.body}`);

    const loginSuccess = check(response, {
        'enterprise login status is 200': (r) => r.status === 200,
        'enterprise login has token': (r) => {
            try {
                const body = JSON.parse(r.body);
                return body.token !== undefined;
            } catch (e) {
                console.log(`[enterpriseLogin] Failed to parse response: ${e}`);
                return false;
            }
        },
    });

    if (loginSuccess && response.status === 200) {
        try {
            const responseData = JSON.parse(response.body);
            // console.log(`[enterpriseLogin] Login successful, token: ${responseData.token ? responseData.token.substring(0, 20) + '...' : 'not found'}`);
            return responseData.token;
        } catch (e) {
            console.log(`[enterpriseLogin] Failed to parse login response: ${e}`);
            return null;
        }
    } else {
        console.log(`[enterpriseLogin] Login failed`);
        return null;
    }
}