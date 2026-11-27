package syllabus

import "time"

// nowFunc is the clock demo progress is dated against; tests replace it.
var nowFunc = time.Now

// demoDomains are the institutions whose grades get a demo curriculum.
var demoDomains = []string{"northgate.edu", "beacon.edu"}

// demoCourseCodes are the catalog courses (see staff's default courses) given a demo curriculum.
var demoCourseCodes = []string{"MATH", "ENG", "PHY", "CHEM", "CS"}

// primaryUpTo is the highest grade level that takes the primary curriculum;
// higher grades take the secondary one.
const primaryUpTo = 5

type demoTopic struct {
	Title   string
	Periods int32
}

type demoUnit struct {
	Title       string
	Description string
	Topics      []demoTopic
}

func t(title string, periods int32) demoTopic { return demoTopic{Title: title, Periods: periods} }

// demoCurriculum is the demo blueprint of a course for a grade level, or nil.
func demoCurriculum(level int32, code string) []demoUnit {
	if level <= primaryUpTo {
		return primaryCurriculum[code]
	}
	return secondaryCurriculum[code]
}

// demoRemarks are the teaching notes left on some covered demo topics.
var demoRemarks = []string{
	"Covered with worked examples; practice worksheet assigned",
	"Revision quiz held at the end of the period",
	"Class discussion went well; a few students need a recap",
	"Extra period used for doubt clearing",
	"Homework set from the end-of-chapter exercises",
}

var secondaryCurriculum = map[string][]demoUnit{
	"MATH": {
		{"Real Numbers", "Divisibility, primes and the nature of rational and irrational numbers.", []demoTopic{
			t("Euclid's Division Lemma", 2), t("Fundamental Theorem of Arithmetic", 2),
			t("Proving Irrationality", 2), t("Decimal Expansions of Rational Numbers", 1),
		}},
		{"Polynomials", "Zeroes, their relation to coefficients, and polynomial division.", []demoTopic{
			t("Geometric Meaning of Zeroes", 2), t("Zeroes and Coefficients", 2), t("Division Algorithm for Polynomials", 2),
		}},
		{"Pair of Linear Equations", "Solving systems of two linear equations in two variables.", []demoTopic{
			t("Graphical Method of Solution", 2), t("Substitution and Elimination", 3), t("Word Problems on Linear Pairs", 2),
		}},
		{"Quadratic Equations", "Forming and solving quadratics, and reading the nature of their roots.", []demoTopic{
			t("Solving by Factorisation", 2), t("Completing the Square and the Formula", 3), t("Nature of Roots and the Discriminant", 2),
		}},
		{"Arithmetic Progressions", "The general term and the sum of an AP.", []demoTopic{
			t("nth Term of an AP", 2), t("Sum of the First n Terms", 2), t("Applications of APs", 1),
		}},
		{"Introduction to Trigonometry", "Trigonometric ratios, identities and heights and distances.", []demoTopic{
			t("Trigonometric Ratios", 2), t("Ratios of Standard Angles", 1), t("Trigonometric Identities", 3), t("Heights and Distances", 3),
		}},
	},
	"PHY": {
		{"Motion", "Describing motion in a straight line and in a circle.", []demoTopic{
			t("Distance, Displacement and Speed", 1), t("Velocity and Acceleration", 2),
			t("Equations of Motion", 3), t("Uniform Circular Motion", 1),
		}},
		{"Force and Laws of Motion", "Newton's three laws and the conservation of momentum.", []demoTopic{
			t("Balanced and Unbalanced Forces", 1), t("Inertia and the First Law", 2),
			t("Momentum and the Second Law", 2), t("Third Law and Conservation of Momentum", 2),
		}},
		{"Gravitation", "The universal law of gravitation and its everyday effects.", []demoTopic{
			t("Universal Law of Gravitation", 2), t("Free Fall and g", 2), t("Thrust, Pressure and Buoyancy", 2),
		}},
		{"Work and Energy", "Work, the forms of energy and power.", []demoTopic{
			t("Work Done by a Force", 2), t("Kinetic and Potential Energy", 2),
			t("Conservation of Energy", 2), t("Power and the Commercial Unit of Energy", 1),
		}},
		{"Electricity", "Current, resistance and the heating effect, with lab work.", []demoTopic{
			t("Electric Current and Circuits", 2), t("Ohm's Law (Lab)", 3),
			t("Resistors in Series and Parallel", 2), t("Heating Effect of Current", 1),
		}},
		{"Light", "Reflection and refraction through mirrors and lenses.", []demoTopic{
			t("Reflection and Spherical Mirrors", 3), t("Refraction and Lenses", 3), t("Power of a Lens", 1),
		}},
	},
	"CHEM": {
		{"Matter in Our Surroundings", "States of matter and how they change.", []demoTopic{
			t("States of Matter", 1), t("Evaporation and Its Effects", 1), t("Change of State", 2),
		}},
		{"Atoms and Molecules", "Laws of chemical combination and the mole.", []demoTopic{
			t("Laws of Chemical Combination", 2), t("Atomic and Molecular Masses", 2), t("The Mole Concept", 3),
		}},
		{"Structure of the Atom", "Atomic models, valency and isotopes.", []demoTopic{
			t("Thomson, Rutherford and Bohr Models", 2), t("Electronic Configuration and Valency", 2), t("Isotopes and Isobars", 1),
		}},
		{"Chemical Reactions and Equations", "Writing, balancing and classifying reactions.", []demoTopic{
			t("Writing and Balancing Equations", 2), t("Types of Chemical Reactions", 3), t("Oxidation, Reduction and Corrosion", 2),
		}},
		{"Acids, Bases and Salts", "Indicators, pH and the salts of everyday life.", []demoTopic{
			t("Indicators and the pH Scale", 2), t("Reactions of Acids and Bases (Lab)", 3), t("Salts in Everyday Life", 1),
		}},
		{"Carbon and Its Compounds", "Covalent bonding, homologous series and functional groups.", []demoTopic{
			t("Covalent Bonding in Carbon", 2), t("Homologous Series and Nomenclature", 2), t("Ethanol and Ethanoic Acid", 2),
		}},
	},
	"ENG": {
		{"Reading Comprehension", "Reading for detail, inference and summary.", []demoTopic{
			t("Factual Passages", 2), t("Discursive Passages", 2), t("Note-Making and Summarising", 2),
		}},
		{"Writing Skills", "Formal and analytical writing for real audiences.", []demoTopic{
			t("Formal Letters", 2), t("Analytical Paragraphs", 2), t("Articles and Reports", 2),
		}},
		{"Grammar in Context", "Grammar practised through texts rather than drills.", []demoTopic{
			t("Tenses and Modals", 2), t("Subject–Verb Agreement", 1), t("Reported Speech", 2), t("Determiners", 1),
		}},
		{"Prose", "Short stories and autobiographical prose.", []demoTopic{
			t("Character and Conflict in the Short Story", 2), t("Autobiographical Writing", 2), t("Narrative Voice and Point of View", 2),
		}},
		{"Poetry", "Reading, reciting and interpreting poems.", []demoTopic{
			t("Imagery and Figurative Language", 2), t("Sonnet and Lyric Forms", 2), t("Recitation and Interpretation", 1),
		}},
		{"Drama", "Reading and staging a one-act play.", []demoTopic{
			t("Reading a One-Act Play", 2), t("Dialogue and Stagecraft", 2),
		}},
	},
	"CS": {
		{"Computational Thinking", "Breaking problems down and describing their solutions.", []demoTopic{
			t("Decomposition and Abstraction", 1), t("Algorithms and Flowcharts", 2), t("Writing Pseudocode", 2),
		}},
		{"Programming with Python", "The core of Python, at the keyboard.", []demoTopic{
			t("Variables, Data Types and Input/Output", 2), t("Conditional Statements", 2), t("Loops", 3), t("Functions", 3),
		}},
		{"Data Structures", "Storing and working with collections of data.", []demoTopic{
			t("Lists and Tuples", 2), t("Dictionaries", 2), t("String Manipulation", 2),
		}},
		{"Databases and SQL", "Relational data and querying it.", []demoTopic{
			t("Relational Database Concepts", 1), t("SELECT Queries", 2), t("Filtering and Sorting Results", 2),
		}},
		{"Cyber Safety and Ethics", "Using technology safely and responsibly.", []demoTopic{
			t("Digital Footprint", 1), t("Passwords and Phishing Awareness", 1), t("Intellectual Property and Licensing", 1),
		}},
	},
}

var primaryCurriculum = map[string][]demoUnit{
	"MATH": {
		{"Numbers up to 100", "Counting, reading and comparing numbers.", []demoTopic{
			t("Counting and Number Names", 2), t("Place Value: Tens and Ones", 2), t("Comparing Numbers", 1), t("Skip Counting", 1),
		}},
		{"Addition", "Putting together, with objects and on paper.", []demoTopic{
			t("Adding Single Digits", 2), t("Adding Without Regrouping", 2), t("Addition Story Problems", 1),
		}},
		{"Subtraction", "Taking away, with objects and on paper.", []demoTopic{
			t("Taking Away", 2), t("Subtracting Without Regrouping", 2), t("Subtraction Story Problems", 1),
		}},
		{"Shapes and Patterns", "Shapes around us and the patterns they make.", []demoTopic{
			t("2D Shapes Around Us", 1), t("3D Shapes", 1), t("Making Patterns", 1),
		}},
		{"Measurement", "Comparing length and weight, telling time and using money.", []demoTopic{
			t("Longer and Shorter", 1), t("Heavier and Lighter", 1), t("Days of the Week", 1), t("Coins and Notes", 2),
		}},
	},
	"ENG": {
		{"Phonics and Sounds", "Letter sounds and blending them into words.", []demoTopic{
			t("Letter Sounds a to z", 3), t("Blending Three-Letter Words", 2), t("Sounds sh, ch and th", 2),
		}},
		{"Reading Readiness", "From pictures to sentences.", []demoTopic{
			t("Picture Reading", 1), t("Sight Words", 2), t("Reading Short Sentences", 2),
		}},
		{"Words and Sentences", "Naming words, doing words and putting them together.", []demoTopic{
			t("Naming Words", 1), t("Doing Words", 1), t("Making Simple Sentences", 2),
		}},
		{"Stories and Rhymes", "Listening, reciting and retelling.", []demoTopic{
			t("Listening to Stories", 1), t("Rhymes and Recitation", 1), t("Retelling a Story", 1),
		}},
		{"Handwriting and Writing", "Forming letters and writing about ourselves.", []demoTopic{
			t("Letter Formation", 2), t("Writing Words Neatly", 1), t("Writing About Myself", 1),
		}},
	},
	"PHY": {
		{"Things Around Us", "Noticing and sorting the world with our senses.", []demoTopic{
			t("Living and Non-Living Things", 1), t("Natural and Made Things", 1), t("Using Our Senses", 1),
		}},
		{"Push and Pull", "What makes things move and stop.", []demoTopic{
			t("What Makes Things Move", 1), t("Rolling and Sliding", 1), t("Toys That Move", 1),
		}},
		{"Light and Shadow", "Where light comes from and what it does.", []demoTopic{
			t("Sources of Light", 1), t("Day and Night", 1), t("Making Shadows", 1),
		}},
		{"Sounds Around Us", "Loud, soft and musical sounds.", []demoTopic{
			t("Loud and Soft Sounds", 1), t("Musical Instruments", 1), t("How We Hear", 1),
		}},
		{"Our Earth and Sky", "The sky by day and night, and the seasons.", []demoTopic{
			t("The Sun, Moon and Stars", 1), t("Weather and Seasons", 2),
		}},
	},
	"CHEM": {
		{"Materials Around Us", "What things are made of.", []demoTopic{
			t("Wood, Metal, Plastic and Glass", 1), t("Hard and Soft Materials", 1), t("Sorting Materials", 1),
		}},
		{"Water", "Using, testing and saving water.", []demoTopic{
			t("Uses of Water", 1), t("Floating and Sinking", 2), t("Saving Water", 1),
		}},
		{"Air", "Air is everywhere, and it moves.", []demoTopic{
			t("Air Is Everywhere", 1), t("Wind: Moving Air", 1), t("Clean Air", 1),
		}},
		{"Mixing and Changing", "What happens when things mix, melt or cook.", []demoTopic{
			t("Things That Dissolve", 2), t("Melting and Freezing", 1), t("How Cooking Changes Food", 1),
		}},
		{"Clean and Safe", "Keeping clean and handling things safely.", []demoTopic{
			t("Soap and Cleaning", 1), t("Handling Household Things Safely", 1),
		}},
	},
	"CS": {
		{"Meet the Computer", "The parts of a computer and what it helps us do.", []demoTopic{
			t("Parts of a Computer", 1), t("Switching On and Off Safely", 1), t("Uses of Computers", 1),
		}},
		{"Mouse and Keyboard", "Pointing, clicking and typing.", []demoTopic{
			t("Holding the Mouse", 1), t("Click, Double-Click and Drag", 2), t("Typing Letters and Numbers", 2),
		}},
		{"Drawing on the Computer", "Making and saving a picture.", []demoTopic{
			t("Pencil and Brush Tools", 1), t("Shapes and Colours", 1), t("Saving My Drawing", 1),
		}},
		{"Thinking in Steps", "Instructions, sequences and patterns, unplugged.", []demoTopic{
			t("Following Instructions", 1), t("Putting Steps in Order", 1), t("Spotting Repeating Patterns", 1),
		}},
		{"Being Safe Online", "Healthy habits and asking for help.", []demoTopic{
			t("Screen Time Habits", 1), t("Asking a Grown-Up for Help", 1),
		}},
	},
}
