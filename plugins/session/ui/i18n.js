let language = "zh-CN";

export function useLocale(locale) {
	language = locale;
}

export function tr(zh, en) {
	return language === "en" ? en : zh;
}
