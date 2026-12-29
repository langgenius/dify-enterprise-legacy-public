import {uploadFile} from '../tests/uploadFile.js';

// Get config to access upload file size setting
const config = JSON.parse(open('../config/default.json'));

function generateRandomTextFile(sizeKB) {
    const targetSize = sizeKB * 1024; // Convert KB to bytes (approximate)
    
    // Pre-generate a base pattern to repeat (efficient for all file sizes)
    const basePattern = "Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor incididunt ut labore et dolore magna aliqua. Ut enim ad minim veniam, quis nostrud exercitation ullamco laboris nisi ut aliquip ex ea commodo consequat.\n";
    
    // Calculate how many times to repeat the pattern
    const patternSize = basePattern.length;
    const repeatCount = Math.ceil(targetSize / patternSize);
    
    // Generate content by repeating pattern and trimming to size
    const content = basePattern.repeat(repeatCount).substring(0, targetSize);
    
    return content;
}

export function caseUploadFile(apiUrl = "", token = "") {
    const fileSizeKB = config.uploadFileSizeKB || 100; // Default to 100KB if not specified
    
    // console.log(`[caseUploadFile] Generating TXT file of ${fileSizeKB}KB`);
    
    // Generate random text file data
    const fileData = generateRandomTextFile(fileSizeKB);
    const fileName = `test_${Math.random().toString(36).substring(7)}.txt`;
    
    uploadFile(
        apiUrl,
        fileData,
        fileName,
        token,
        "dify-benchmark"
    );
}