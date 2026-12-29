import http from 'k6/http';
import {check} from 'k6';


export function uploadFile(urlPrefix, fileData, fileName = "test.txt", token = "", user = "k6-test") {
    const fileSize = typeof fileData === 'string' ? fileData.length : fileData.byteLength;
    // console.log(`[uploadFile] Uploading ${fileName}, size: ${fileSize} bytes`);
    
    const formData = {
        file: http.file(fileData, fileName, 'text/plain'),
        user: user
    };
    
    const params = {
        headers: {
            'Authorization': 'Bearer ' + token
        }
    };

    const url = `${urlPrefix}/files/upload`;
    
    const res = http.post(url, formData, params);
    
    // console.log(`[uploadFile] Response status: ${res.status}`);
    // console.log(`[uploadFile] Response body: ${res.body}`);
    
    check(res, {
        'uploadFile is status 201': (r) => r.status === 201,
    });
    
    return res;
}


