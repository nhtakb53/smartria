// 환경 변수 설정.

// Matter 명세가 금지한 passcode (Core 5.1.7.1)
const FORBIDDEN_PASSCODES = [
    0, 11111111, 22222222, 33333333, 44444444, 55555555, 66666666, 77777777, 88888888, 99999999, 12345678, 87654321,
];

export interface Config {
    smartriaUrl: string;
    smartriaToken: string;
    readOnly: boolean;
    storagePath: string;
    passcode: number;
    discriminator: number;
    port: number;
}

function intEnv(name: string, fallback: number) {
    const raw = process.env[name];
    if (raw === undefined || raw.trim() === "") return fallback;
    const value = Number(raw.trim());
    if (!Number.isInteger(value)) throw new Error(`${name} 값이 정수가 아니다: ${raw}`);
    return value;
}

function boolEnv(name: string) {
    const raw = (process.env[name] ?? "").trim().toLowerCase();
    return raw === "1" || raw === "true" || raw === "yes";
}

export function loadConfig(storagePath: string): Config {
    const passcode = intEnv("MATTER_PASSCODE", 20202021);
    if (passcode < 1 || passcode > 99999998 || FORBIDDEN_PASSCODES.includes(passcode)) {
        throw new Error(`MATTER_PASSCODE ${passcode}는 쓸 수 없다. 1~99999998 사이, 같은 숫자 반복이나 12345678 같은 값은 안 된다`);
    }
    const discriminator = intEnv("MATTER_DISCRIMINATOR", 3840);
    if (discriminator < 0 || discriminator > 4095) {
        throw new Error(`MATTER_DISCRIMINATOR ${discriminator}는 0~4095 사이여야 한다`);
    }
    return {
        smartriaUrl: (process.env.SMARTRIA_URL || "http://127.0.0.1:8730").replace(/\/+$/, ""),
        smartriaToken: process.env.SMARTRIA_TOKEN ?? "",
        readOnly: boolEnv("SMARTRIA_READONLY"),
        storagePath,
        passcode,
        discriminator,
        port: intEnv("MATTER_PORT", 5540),
    };
}
