// 한 줄 로그. matter.js 로그 수준과 상관없이 항상 찍는다.

export function stamp() {
    const d = new Date();
    const pad = (n: number, w = 2) => String(n).padStart(w, "0");
    return (
        `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ` +
        `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`
    );
}

export const log = {
    info(msg: string) {
        console.log(`${stamp()} INFO  bridge ${msg}`);
    },
    warn(msg: string) {
        console.log(`${stamp()} WARN  bridge ${msg}`);
    },
    error(msg: string) {
        console.log(`${stamp()} ERROR bridge ${msg}`);
    },
};

export function errorText(e: unknown) {
    if (e instanceof Error) {
        const cause = e.cause instanceof Error ? ` (${e.cause.message})` : "";
        return `${e.message}${cause}`;
    }
    return String(e);
}
