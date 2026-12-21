package app

import (
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// MyGo resolves extensions, aliases and manual language choices to a canonical
// Name. Its tokenizers don't expose their word tables. These lists are shared
// read-only across documents, including templates with different host languages.
func languageKeywords(lang *editor.Language) []string {
	if lang == nil {
		return nil
	}
	return completionKeywords[lang.Name]
}

const (
	jsKeywords = `as async await break case catch class const continue debugger default delete do else export
		extends false finally for from function get if import in instanceof let new null of return set static
		super switch this throw true try typeof undefined var void while with yield`
	cFamilyKeywords = `auto bool break case char const continue default do double else enum extern false float
		for goto if inline int long register return short signed sizeof static struct switch true typedef
		union unsigned void volatile while`
	rubyKeywords = `alias and begin break case class def defined? do else elsif end ensure false for if in
		module next nil not or redo rescue retry return self super then true undef unless until when while yield`
)

var completionKeywords = map[string][]string{
	"Go": strings.Fields(`break case chan const continue default defer else fallthrough for func go goto if
		import interface map package range return select struct switch type var false iota nil true`),
	"JavaScript": strings.Fields(jsKeywords),
	"TypeScript": strings.Fields(jsKeywords + ` abstract any bigint boolean declare enum implements infer
		interface is keyof module namespace never number object override private protected public readonly
		satisfies string symbol type unknown`),
	"TSX": strings.Fields(jsKeywords + ` abstract any bigint boolean declare enum implements infer
		interface is keyof module namespace never number object override private protected public readonly
		satisfies string symbol type unknown`),
	"Python": strings.Fields(`False None True and as assert async await break case class continue def del elif
		else except finally for from global if import in is lambda match nonlocal not or pass raise return
		try while with yield`),
	"Rust": strings.Fields(`Self as async await break const continue crate dyn else enum extern false fn for
		if impl in let loop match mod move mut pub ref return self static struct super trait true type unsafe
		use where while`),
	"C": strings.Fields(cFamilyKeywords + ` restrict _Alignas _Alignof _Atomic _Bool _Complex _Generic
		_Imaginary _Noreturn _Static_assert _Thread_local`),
	"C++": strings.Fields(cFamilyKeywords + ` alignas alignof and and_eq asm bitand bitor catch char8_t
		char16_t char32_t class co_await co_return co_yield compl concept const_cast consteval constexpr
		constinit decltype delete dynamic_cast explicit export final friend mutable namespace new noexcept
		not not_eq nullptr operator or or_eq override private protected public reinterpret_cast requires
		static_assert static_cast template this thread_local throw try typeid typename using virtual wchar_t
		xor xor_eq`),
	"C#": strings.Fields(`abstract as async await base bool break byte case catch char checked class const
		continue decimal default delegate do double else enum event explicit extern false finally fixed float
		for foreach get goto if implicit in init int interface internal is lock long namespace new null object
		operator out override params private protected public readonly record ref return sbyte sealed set short
		sizeof stackalloc static string struct switch this throw true try typeof uint ulong unchecked unsafe
		ushort using var virtual void volatile when where while yield`),
	"Java": strings.Fields(`abstract assert boolean break byte case catch char class const continue default
		do double else enum extends false final finally float for goto if implements import instanceof int
		interface long native new null package permits private protected public record return sealed short
		static strictfp super switch synchronized this throw throws transient true try var void volatile while yield`),
	"Kotlin": strings.Fields(`abstract actual annotation as break by catch class companion const constructor
		continue crossinline data delegate do dynamic else enum expect external false field file final finally
		for fun get if import in infix init inline inner interface internal is lateinit noinline null object
		open operator out override package param private property protected public receiver reified return
		sealed set setparam super suspend tailrec this throw true try typealias typeof val var vararg when where while`),
	"Scala": strings.Fields(`abstract case catch class def derives do else end enum export extends extension
		false final finally for forSome given if implicit import inline lazy match new null object opaque
		override package private protected return sealed super then this throw trait transparent true try type
		using val var while with yield`),
	"Swift": strings.Fields(`Self actor any as associatedtype async await break case catch class continue
		convenience default defer deinit do else enum extension fallthrough false fileprivate final for func
		guard if import in init inout internal is isolated lazy let mutating nil nonisolated nonmutating open
		operator override precedencegroup private protocol public repeat required rethrows return self some
		static struct subscript super switch throw throws true try typealias unowned var weak where while`),
	"Dart": strings.Fields(`abstract as assert async await base break case catch class const continue covariant
		default deferred do else enum export extends extension external factory false final finally for get hide
		if implements import in interface is late library mixin new null on operator part required rethrow return
		sealed set show static super switch sync this throw true try typedef var void when while with yield`),
	"Shell": strings.Fields(`alias break case continue coproc declare do done elif else esac eval exec exit
		export fi for function if in local readonly return select set shift source then time trap unset until while`),
	"SQL": strings.Fields(`ADD ALL ALTER ANALYZE AND AS ASC BEGIN BETWEEN BY CASCADE CASE CHECK COLUMN COMMIT
		CONFLICT CONSTRAINT CREATE CROSS DATABASE DEFAULT DELETE DESC DISTINCT DO DROP ELSE END EXISTS EXPLAIN
		FALSE FOREIGN FROM FULL FUNCTION GRANT GROUP HAVING IF IN INDEX INNER INSERT INTO IS JOIN KEY LEFT
		LIKE LIMIT NATURAL NOT NOTHING NULL OFFSET ON OR ORDER OUTER PRIMARY PROCEDURE RECURSIVE REFERENCES
		REPLACE RETURNING REVOKE RIGHT ROLLBACK SCHEMA SELECT SET TABLE TEMPORARY THEN TRANSACTION TRIGGER
		TRUE UNION UNIQUE UPDATE USING VALUES VIEW WHEN WHERE WITH`),
	"R":    strings.Fields("FALSE Inf NA NULL NaN TRUE break else for function if in next repeat return while"),
	"Ruby": strings.Fields(rubyKeywords),
	"ERB":  strings.Fields(rubyKeywords),
	"Lua": strings.Fields(`and break do else elseif end false for function goto if in local nil not or repeat
		return then true until while`),
	"PHP": strings.Fields(`abstract and array as break callable case catch class clone const continue declare
		default do echo else elseif empty enddeclare endfor endforeach endif endswitch endwhile enum extends
		false final finally fn for foreach function global goto if implements include include_once instanceof
		insteadof interface isset list match namespace new null or print private protected public readonly
		require require_once return static switch throw trait true try unset use var while xor yield`),
	"Zig": strings.Fields(`addrspace align allowzero and anyframe anytype asm async await break callconv catch
		comptime const continue defer else enum errdefer error export extern false fn for if inline linksection
		noalias noinline nosuspend null opaque or orelse packed pub resume return struct suspend switch test
		threadlocal true try undefined union unreachable usingnamespace var volatile while`),
	"Dockerfile": strings.Fields(`ADD ARG AS CMD COPY ENTRYPOINT ENV EXPOSE FROM HEALTHCHECK LABEL ONBUILD
		RUN SHELL STOPSIGNAL USER VOLUME WORKDIR`),
	"Makefile": strings.Fields("define else endef endif export ifdef ifeq ifndef ifneq include override unexport"),
	"Protobuf": strings.Fields(`enum extend extensions false import map max message oneof option optional
		package public repeated required reserved returns rpc service stream syntax to true weak`),
	"GraphQL": strings.Fields(`directive enum extend false fragment implements input interface mutation null
		on query repeatable scalar schema subscription true type union`),
	"Nix": strings.Fields("assert else false if in inherit let null or rec then true with"),
	"HCL": strings.Fields(`data else endfor endif false for if in locals module null output provider resource
		terraform true variable`),
	"Jinja": strings.Fields(`and as autoescape block break call context continue do elif else endautoescape
		endblock endcall endfilter endfor endif endmacro endraw endset endwith extends false filter for from
		if ignore import in include is macro missing none not or raw recursive required scoped set true with without`),
	"JSON": strings.Fields("false null true"),
	"YAML": strings.Fields("false null true"),
	"TOML": strings.Fields("false true"),
	"CSS": strings.Fields(`absolute auto block flex fixed grid hidden important inherit initial inline inline-block
		none relative revert revert-layer static sticky transparent unset visible`),
	"HTML": strings.Fields(`article aside body button class code div footer form head header html href img input
		label link main meta nav script section span style table title type`),
	"Svelte": strings.Fields(jsKeywords + " each key snippet render"),
}
