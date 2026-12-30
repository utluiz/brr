package main

import "brr/regexlib"

// sources are the collections the library is made from, in the order in
// which a pattern that several of them have is taken: the app's own first,
// then the ones that say most of each pattern. Each has a folder under
// regexlib/sources/ that is named by its id, with its files as it
// publishes them, its licence, and SOURCE.txt, which says where they are
// from and at which commit. A collection is taken only under a licence
// that lets the app be sold with it: none here asks more than its notice.
var sources = []source{
	{regexlib.Source{ID: regexlib.Own, Name: "brr", Licence: "MIT"}, readOwn},
	{regexlib.Source{ID: "regexhub", Name: "RegexHub", URL: "https://github.com/lukehaas/RegexHub",
		Licence: "MIT", Copyright: "Copyright (c) 2016 Luke Haas"}, readRegexHub},
	{regexlib.Source{ID: "cyberchef", Name: "CyberChef", URL: "https://github.com/gchq/CyberChef",
		Licence: "Apache-2.0", Copyright: "Crown Copyright 2018"}, readChef},
	{regexlib.Source{ID: "regex-snippets", Name: "RegEx Snippets", URL: "https://github.com/jeffreyshen19/RegEx-Snippets",
		Licence: "CC0-1.0"}, readPage},
	{regexlib.Source{ID: "commonregex", Name: "CommonRegex", URL: "https://github.com/madisonmay/CommonRegex",
		Licence: "MIT", Copyright: "Copyright (c) 2014 Madison May"}, readCommonRegex},
	{regexlib.Source{ID: "dfir-regex", Name: "DFIRRegex", URL: "https://github.com/AndrewRathbun/DFIRRegex",
		Licence: "MIT", Copyright: "Copyright (c) 2021 Andrew Rathbun"}, readTable},
	{regexlib.Source{ID: "vscode-regex-snippets", Name: "Regex Snippets for VS Code", URL: "https://github.com/monizb/vscode-regex-snippets",
		Licence: "MIT", Copyright: "Copyright (c) 2020 Monish Basaniwal"}, readSnippets},
	{regexlib.Source{ID: "regexpattern", Name: "regexpattern", URL: "https://github.com/agungnursatria/regexpattern",
		Licence: "BSD-3-Clause", Copyright: "Copyright (c) 2020, Agung Nursatria"}, readDart},
	{regexlib.Source{ID: "microregex", Name: "microregex", URL: "https://github.com/Maddoxx88/microregex",
		Licence: "Apache-2.0"}, readMicroregex},
	{regexlib.Source{ID: "xemplar", Name: "xemplar", URL: "https://github.com/wearefractal/xemplar",
		Licence: "MIT", Copyright: "Copyright (c) 2012 Fractal"}, readCoffee},
	{regexlib.Source{ID: "parse-torrent-name", Name: "parse-torrent-name", URL: "https://github.com/divijbindlish/parse-torrent-name",
		Licence: "MIT", Copyright: "Copyright (c) Divij Bindlish"}, readReleaseNames},
	{regexlib.Source{ID: "tvnamer", Name: "tvnamer", URL: "https://github.com/dbr/tvnamer",
		Licence: "Unlicense", Copyright: "Copyright 2011-2012 Ben Dickson (dbr)"}, readEpisodeNames},
	{regexlib.Source{ID: "grok", Name: "Logstash grok patterns", URL: "https://github.com/logstash-plugins/logstash-patterns-core",
		Licence: "Apache-2.0", Copyright: "Copyright 2020 Elastic and contributors"}, readGrok},
	{regexlib.Source{ID: "recognizers-text", Name: "Recognizers-Text", URL: "https://github.com/microsoft/Recognizers-Text",
		Licence: "MIT", Copyright: "Copyright (c) Microsoft Corporation"}, readRecognizers},
}
